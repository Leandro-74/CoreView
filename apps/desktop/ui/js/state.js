import { ApiError, bridge } from "./tauri_bridge.js";

const DEVICE_KEY = "coreview.desktop.selectedDeviceId";
const USER_MODE_KEY = "coreview.desktop.linuxUserMode";

function readBool(key, fallback) {
  try {
    const v = localStorage.getItem(key);
    if (v === "true") return true;
    if (v === "false") return false;
  } catch (_) {}
  return fallback;
}

function readStr(key, fallback) {
  try {
    return localStorage.getItem(key) || fallback;
  } catch (_) {}
  return fallback;
}

export const store = {
  route: "overview",
  setupOnlyAgent: false,
  session: null,
  devices: [],
  selectedDeviceId: readStr(DEVICE_KEY, ""),
  deviceDetail: null,
  reports: [],
  reportsMeta: { deviceId: "", window: "15m" },
  reportsWindow: "15m",
  timeline: [],
  timelineWindow: "24h",
  timelineCategory: "all",
  incidents: [],
  incidentFilter: "all",
  incidentScope: "all",
  firingBadgeCount: 0,
  viewerConfig: { report_interval_seconds: 1 },
  localAgent: null,
  linuxUserMode: readBool(USER_MODE_KEY, true),
  paused: false,
  lastSyncedAt: null,
  rateLimited: false
};

const listeners = new Set();
let pollTimer = null;
let scheduledIntervalMs = 0;
let inFlight = false;
let lastSlowSyncMs = 0;
let pendingRefresh = false;
let pendingForceAll = false;

export function subscribe(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function notify() {
  for (const fn of listeners) {
    fn(store);
  }
}

export function getIntervalSeconds() {
  const sec = Number(store.viewerConfig?.report_interval_seconds);
  return Number.isFinite(sec) && sec >= 1 ? Math.round(sec) : 1;
}

export function setLinuxUserMode(userMode) {
  store.linuxUserMode = Boolean(userMode);
  try {
    localStorage.setItem(USER_MODE_KEY, String(store.linuxUserMode));
  } catch (_) {}
}

export function setSelectedDevice(id) {
  store.selectedDeviceId = id || "";
  try {
    localStorage.setItem(DEVICE_KEY, store.selectedDeviceId);
  } catch (_) {}
  store.deviceDetail = null;
  store.reports = [];
  store.reportsMeta = { deviceId: "", window: store.reportsWindow };
  store.timeline = [];
  notify();
}

export function togglePaused() {
  store.paused = !store.paused;
  schedulePoll();
  notify();
}

export function resetStore() {
  stopPolling();
  store.session = null;
  store.devices = [];
  store.deviceDetail = null;
  store.reports = [];
  store.reportsMeta = { deviceId: "", window: store.reportsWindow };
  store.timeline = [];
  store.incidents = [];
  store.firingBadgeCount = 0;
  store.viewerConfig = { report_interval_seconds: 1 };
  store.paused = false;
  store.lastSyncedAt = null;
  store.rateLimited = false;
  lastSlowSyncMs = 0;
  pendingRefresh = false;
  pendingForceAll = false;
}

const WINDOW_MS = {
  "15m": 15 * 60 * 1000,
  "1h": 60 * 60 * 1000,
  "6h": 6 * 60 * 60 * 1000,
  "24h": 24 * 60 * 60 * 1000,
  "7d": 7 * 24 * 60 * 60 * 1000,
  "30d": 30 * 24 * 60 * 60 * 1000
};

export function windowSinceISO(winKey) {
  const ms = WINDOW_MS[winKey];
  return ms ? new Date(Date.now() - ms).toISOString() : "";
}

function appendLatestReport(report, winKey) {
  if (!report) return;
  const list = store.reports || [];
  const last = list[list.length - 1];
  const isSame = last &&
    last.boot_id === report.boot_id &&
    last.agent_start_id === report.agent_start_id &&
    last.seq === report.seq &&
    last.ingested_at === report.ingested_at;
  if (!isSame) list.push(report);

  const span = WINDOW_MS[winKey];
  if (span) {
    const cutoff = Date.now() - span;
    while (list.length > 1) {
      const ts = Date.parse(list[0].ingested_at);
      if (Number.isFinite(ts) && ts < cutoff) list.shift();
      else break;
    }
  }
  if (list.length > 2000) list.splice(0, list.length - 2000);
  store.reports = list;
}

function syncDeviceInFleet(detail) {
  if (!detail || !Array.isArray(store.devices)) return;
  const idx = store.devices.findIndex((d) => d.id === detail.id);
  if (idx >= 0) {
    const { latest_report: _ignored, ...view } = detail;
    store.devices[idx] = view;
  }
}

export async function refreshLocalAgent() {
  try {
    store.localAgent = await bridge.getLocalAgentStatus(store.linuxUserMode);
    if (store.localAgent && typeof store.localAgent.user_mode === "boolean") {
      store.linuxUserMode = store.localAgent.user_mode;
    }
  } catch (err) {
    console.error("local agent status error", err);
  }
  notify();
}

export async function refreshData(forceAll = false) {
  if (!store.session || !store.session.has_token) return;
  if (inFlight) {
    pendingForceAll = pendingForceAll || forceAll;
    pendingRefresh = true;
    return;
  }
  inFlight = true;
  try {
    let force = forceAll;
    do {
      pendingRefresh = false;
      const runForceAll = force || pendingForceAll;
      pendingForceAll = false;
      force = false;
      await refreshOnce(runForceAll);
      notify();
    } while (pendingRefresh && store.session && store.session.has_token);
  } finally {
    inFlight = false;
  }
}

async function refreshOnce(forceAll) {
  const snapshotSess = store.session;
  const snapshotRoute = store.route;
  let snapshotDeviceId = store.selectedDeviceId;
  const snapshotReportsWin = store.reportsWindow;
  const snapshotTlWin = store.timelineWindow;
  const snapshotIncFilter = store.incidentFilter;
  const snapshotIncScope = store.incidentScope;
  const isStale = () =>
    store.session !== snapshotSess ||
    store.route !== snapshotRoute ||
    store.selectedDeviceId !== snapshotDeviceId ||
    store.reportsWindow !== snapshotReportsWin ||
    store.timelineWindow !== snapshotTlWin ||
    store.incidentFilter !== snapshotIncFilter ||
    store.incidentScope !== snapshotIncScope;

  const now = Date.now();
  const prevIntervalSec = getIntervalSeconds();
  const doSlow = forceAll || (now - lastSlowSyncMs >= 10000);

  try {
    if (doSlow) {
      const [devices, firingIncidents, cfg] = await Promise.all([
        bridge.listDevices(),
        bridge.listIncidents({ state: "firing", limit: 200 }),
        bridge.getViewerConfig()
      ]);
      if (isStale()) return;
      store.devices = Array.isArray(devices) ? devices : [];
      const firingList = Array.isArray(firingIncidents) ? firingIncidents : [];
      store.firingBadgeCount = firingList.filter((i) => !i.acked_at).length;
      if (cfg && typeof cfg.report_interval_seconds === "number") {
        store.viewerConfig = cfg;
      }
      if (!store.selectedDeviceId && store.route === "overview") {
        store.incidents = firingList;
      }
      lastSlowSyncMs = Date.now();
    }

    if (
      store.selectedDeviceId &&
      store.devices.length < 1000 &&
      !store.devices.some((d) => d.id === store.selectedDeviceId)
    ) {
      store.selectedDeviceId = "";
      snapshotDeviceId = "";
      store.deviceDetail = null;
      store.reports = [];
      store.reportsMeta = { deviceId: "", window: store.reportsWindow };
      store.timeline = [];
      try { localStorage.setItem(DEVICE_KEY, ""); } catch (_) {}
    }

    const activeId = store.selectedDeviceId;

    if (store.route === "overview") {
      if (activeId) {
        const needFull = forceAll || store.reports.length === 0 ||
          store.reportsMeta.deviceId !== activeId || store.reportsMeta.window !== "15m";
        if (needFull) {
          const since15m = windowSinceISO("15m");
          const [detail, reports, timeline] = await Promise.all([
            bridge.getDevice(activeId),
            bridge.getDeviceReports(activeId, { since: since15m, order: "desc", limit: 300 }),
            bridge.getDeviceTimeline(activeId, { order: "desc", limit: 15 })
          ]);
          if (isStale()) return;
          store.deviceDetail = detail;
          syncDeviceInFleet(detail);
          store.reports = Array.isArray(reports) ? reports.reverse() : [];
          store.reportsMeta = { deviceId: activeId, window: "15m" };
          store.timeline = Array.isArray(timeline) ? timeline.reverse() : [];
        } else {
          const detail = await bridge.getDevice(activeId);
          if (isStale()) return;
          store.deviceDetail = detail;
          syncDeviceInFleet(detail);
          appendLatestReport(detail?.latest_report, "15m");
          if (doSlow) {
            const recent = await bridge.getDeviceTimeline(activeId, { order: "desc", limit: 15 });
            if (isStale()) return;
            store.timeline = Array.isArray(recent) ? recent.reverse() : [];
          }
        }
      } else if (!doSlow) {
        const fleet = await bridge.listDevices();
        if (isStale()) return;
        store.devices = Array.isArray(fleet) ? fleet : [];
      }
    } else if (store.route === "metrics" && activeId) {
      const needFull = forceAll || store.reports.length === 0 ||
        store.reportsMeta.deviceId !== activeId || store.reportsMeta.window !== store.reportsWindow;
      if (needFull) {
        const since = windowSinceISO(store.reportsWindow);
        const [detail, reports] = await Promise.all([
          bridge.getDevice(activeId),
          bridge.getDeviceReports(activeId, { since, order: "desc", limit: 2000 })
        ]);
        if (isStale()) return;
        store.deviceDetail = detail;
        syncDeviceInFleet(detail);
        store.reports = Array.isArray(reports) ? reports.reverse() : [];
        store.reportsMeta = { deviceId: activeId, window: store.reportsWindow };
      } else {
        const detail = await bridge.getDevice(activeId);
        if (isStale()) return;
        store.deviceDetail = detail;
        syncDeviceInFleet(detail);
        appendLatestReport(detail?.latest_report, store.reportsWindow);
      }
    } else if (store.route === "timeline" && activeId) {
      const since = windowSinceISO(store.timelineWindow);
      const tl = await bridge.getDeviceTimeline(activeId, { since, order: "desc", limit: 1000 });
      if (isStale()) return;
      store.timeline = Array.isArray(tl) ? tl.reverse() : [];
    } else if (store.route === "incidents") {
      const params = { limit: 500 };
      if (store.incidentFilter !== "all") params.state = store.incidentFilter;
      if (store.incidentScope === "selected" && activeId) params.device_id = activeId;
      const incs = await bridge.listIncidents(params);
      if (isStale()) return;
      store.incidents = Array.isArray(incs) ? incs : [];
    } else if (store.route === "agent" && doSlow) {
      const st = await bridge.getLocalAgentStatus(store.linuxUserMode);
      if (isStale()) return;
      store.localAgent = st;
    }

    const wasRateLimited = store.rateLimited;
    store.rateLimited = false;
    store.lastSyncedAt = new Date();
    if (wasRateLimited || getIntervalSeconds() !== prevIntervalSec) {
      schedulePoll();
    }
  } catch (err) {
    if (err instanceof ApiError && err.status === 429) {
      store.rateLimited = true;
      schedulePoll();
    } else if (!(err instanceof ApiError && err.status === 401)) {
      console.error("sync error", err);
    }
  }
}

export function schedulePoll() {
  const baseMs = getIntervalSeconds() * 1000;
  const targetMs = store.rateLimited ? Math.max(baseMs * 4, 10000) : baseMs;

  if (!store.session || !store.session.has_token || store.paused) {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
      scheduledIntervalMs = 0;
    }
    return;
  }

  if (pollTimer && scheduledIntervalMs === targetMs) return;
  if (pollTimer) clearInterval(pollTimer);
  scheduledIntervalMs = targetMs;
  pollTimer = setInterval(() => {
    if (!document.hidden) {
      refreshData(false);
    }
  }, targetMs);
}

export function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
    scheduledIntervalMs = 0;
  }
}

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && store.session && store.session.has_token && !store.paused) {
    refreshData(false);
  }
});
