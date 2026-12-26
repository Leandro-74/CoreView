import { api, ApiError } from "./api.js";

const DEVICE_KEY = "coreview.selectedDeviceId";

function readStoredString(key, fallback) {
  try {
    return localStorage.getItem(key) || fallback;
  } catch (_) {
    return fallback;
  }
}

export const store = {
  route: "overview",
  settingsTab: "appearance",
  user: null,
  setupRequired: false,
  devices: [],
  selectedDeviceId: readStoredString(DEVICE_KEY, ""),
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
  rules: [],
  settings: null,
  reportSettings: null,
  channels: [],
  paused: false,
  lastSyncedAt: null,
  rateLimited: false,
  loading: false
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
  const sec = Number(store.settings?.report_interval_seconds);
  return Number.isFinite(sec) && sec >= 1 ? Math.round(sec) : 1;
}

export function setServerInterval(seconds) {
  const clamped = Math.max(1, Math.min(3600, Math.round(Number(seconds) || 1)));
  store.settings = { ...(store.settings || {}), report_interval_seconds: clamped };
  schedulePoll();
  notify();
}

export function routeHref(route, overrides = {}) {
  const r = route || store.route || "overview";
  const sp = new URLSearchParams();
  const device = overrides.device !== undefined ? overrides.device : store.selectedDeviceId;
  if (device && r !== "settings" && r !== "rules") sp.set("device", device);

  if (r === "metrics") {
    const win = overrides.win ?? store.reportsWindow;
    if (win && win !== "15m") sp.set("win", win);
  } else if (r === "timeline") {
    const win = overrides.win ?? store.timelineWindow;
    const cat = overrides.cat ?? store.timelineCategory;
    if (win && win !== "24h") sp.set("win", win);
    if (cat && cat !== "all") sp.set("cat", cat);
  } else if (r === "incidents") {
    const st = overrides.state ?? store.incidentFilter;
    const sc = overrides.scope ?? store.incidentScope;
    if (st && st !== "all") sp.set("state", st);
    if (sc && sc !== "all") sp.set("scope", sc);
  } else if (r === "settings") {
    const tab = overrides.tab ?? store.settingsTab;
    if (tab && tab !== "appearance") sp.set("tab", tab);
  }
  const qs = sp.toString();
  return qs ? `#/${r}?${qs}` : `#/${r}`;
}

export function syncUrlState() {
  const next = routeHref(store.route);
  if (window.location.hash !== next) {
    history.replaceState(null, "", next);
  }
}

export function resetStore() {
  stopPolling();
  store.user = null;
  store.setupRequired = false;
  store.devices = [];
  store.deviceDetail = null;
  store.reports = [];
  store.reportsMeta = { deviceId: "", window: store.reportsWindow };
  store.timeline = [];
  store.incidents = [];
  store.firingBadgeCount = 0;
  store.rules = [];
  store.settings = null;
  store.reportSettings = null;
  store.channels = [];
  store.paused = false;
  store.lastSyncedAt = null;
  store.rateLimited = false;
  store.loading = false;
  lastSlowSyncMs = 0;
  pendingRefresh = false;
  pendingForceAll = false;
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
  syncUrlState();
  notify();
}

export function togglePaused() {
  store.paused = !store.paused;
  schedulePoll();
  notify();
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
  if (!isSame) {
    list.push(report);
  }
  const span = WINDOW_MS[winKey];
  if (span) {
    const cutoff = Date.now() - span;
    while (list.length > 1) {
      const ts = Date.parse(list[0].ingested_at);
      if (Number.isFinite(ts) && ts < cutoff) list.shift();
      else break;
    }
  }
  if (list.length > 2000) {
    list.splice(0, list.length - 2000);
  }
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

export async function refreshData(forceAll = false) {
  if (!store.user) return;
  if (inFlight) {
    // Coalesce instead of dropping: the running loop picks this up
    // when the current pass finishes.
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
    } while (pendingRefresh && store.user);
  } finally {
    inFlight = false;
    store.loading = false;
  }
}

async function refreshOnce(forceAll) {
  const snapshotUser = store.user;
  const snapshotRoute = store.route;
  let snapshotDeviceId = store.selectedDeviceId;
  const snapshotReportsWin = store.reportsWindow;
  const snapshotTlWin = store.timelineWindow;
  const snapshotTlCat = store.timelineCategory;
  const snapshotIncFilter = store.incidentFilter;
  const snapshotIncScope = store.incidentScope;
  const snapshotSettingsTab = store.settingsTab;
  const isStale = () =>
    store.user !== snapshotUser ||
    store.route !== snapshotRoute ||
    store.selectedDeviceId !== snapshotDeviceId ||
    store.reportsWindow !== snapshotReportsWin ||
    store.timelineWindow !== snapshotTlWin ||
    store.timelineCategory !== snapshotTlCat ||
    store.incidentFilter !== snapshotIncFilter ||
    store.incidentScope !== snapshotIncScope ||
    store.settingsTab !== snapshotSettingsTab;
  const now = Date.now();
  const prevIntervalSec = getIntervalSeconds();
  // Slow metadata sync runs on a fixed 10s cadence (docs/GUI_API.md),
  // independent of the agent report interval.
  const doSlow = forceAll || !store.settings || (now - lastSlowSyncMs >= 10000);

  try {
    if (doSlow) {
      const [devices, firingIncidents, settings] = await Promise.all([
        api.listDevices(),
        api.listIncidents({ state: "firing", limit: 200 }),
        api.getSettings()
      ]);
      if (isStale()) return;
      store.devices = Array.isArray(devices) ? devices : [];
      const firingList = Array.isArray(firingIncidents) ? firingIncidents : [];
      store.firingBadgeCount = firingList.filter((i) => !i.acked_at).length;
      if (settings && typeof settings.report_interval_seconds === "number") {
        store.settings = settings;
      }
      if (!store.selectedDeviceId && store.route === "overview") {
        store.incidents = firingList;
      }
      lastSlowSyncMs = Date.now();
    }

    // Only clear the selection when the fleet list is complete: past the
    // server's 1000-device cap the selected device may simply be
    // truncated out of the first page, not deleted.
    if (store.selectedDeviceId && store.devices.length < 1000 &&
        !store.devices.some((d) => d.id === store.selectedDeviceId)) {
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
        const needFullReports = forceAll || store.reports.length === 0 ||
          store.reportsMeta.deviceId !== activeId || store.reportsMeta.window !== "15m";
        if (needFullReports) {
          const since15m = windowSinceISO("15m");
          // Fetch newest-first so the limit keeps the recent end of the
          // window, then reverse back to chronological order for the store.
          const [detail, reports, timeline] = await Promise.all([
            api.getDevice(activeId),
            api.getReports(activeId, { since: since15m, order: "desc", limit: 300 }),
            api.getTimeline(activeId, { order: "desc", limit: 15 })
          ]);
          if (isStale()) return;
          store.deviceDetail = detail;
          syncDeviceInFleet(detail);
          store.reports = Array.isArray(reports) ? reports.reverse() : [];
          store.reportsMeta = { deviceId: activeId, window: "15m" };
          store.timeline = Array.isArray(timeline) ? timeline.reverse() : [];
        } else {
          const detail = await api.getDevice(activeId);
          if (isStale()) return;
          store.deviceDetail = detail;
          syncDeviceInFleet(detail);
          appendLatestReport(detail?.latest_report, "15m");
          if (doSlow) {
            const recent = await api.getTimeline(activeId, { order: "desc", limit: 15 });
            if (isStale()) return;
            store.timeline = recent ? recent.reverse() : [];
          }
        }
      } else if (!doSlow) {
        const fleet = await api.listDevices();
        if (isStale()) return;
        store.devices = fleet || [];
      }
    } else if (store.route === "metrics" && activeId) {
      const needFullReports = forceAll || store.reports.length === 0 ||
        store.reportsMeta.deviceId !== activeId || store.reportsMeta.window !== store.reportsWindow;
      if (needFullReports) {
        const since = windowSinceISO(store.reportsWindow);
        const [detail, reports] = await Promise.all([
          api.getDevice(activeId),
          api.getReports(activeId, { since, order: "desc", limit: 2000 })
        ]);
        if (isStale()) return;
        store.deviceDetail = detail;
        syncDeviceInFleet(detail);
        store.reports = Array.isArray(reports) ? reports.reverse() : [];
        store.reportsMeta = { deviceId: activeId, window: store.reportsWindow };
      } else {
        const detail = await api.getDevice(activeId);
        if (isStale()) return;
        store.deviceDetail = detail;
        syncDeviceInFleet(detail);
        appendLatestReport(detail?.latest_report, store.reportsWindow);
      }
    } else if (store.route === "timeline" && activeId) {
      const since = windowSinceISO(store.timelineWindow);
      const tl = await api.getTimeline(activeId, { since, order: "desc", limit: 1000 });
      if (isStale()) return;
      store.timeline = tl ? tl.reverse() : [];
    } else if (store.route === "incidents") {
      const params = { limit: 500 };
      if (store.incidentFilter !== "all") params.state = store.incidentFilter;
      if (store.incidentScope === "selected" && activeId) params.device_id = activeId;
      const incs = await api.listIncidents(params);
      if (isStale()) return;
      store.incidents = incs || [];
    } else if (store.route === "rules" && (forceAll || store.rules.length === 0 || doSlow)) {
      const rules = await api.listRules();
      if (isStale()) return;
      store.rules = rules || [];
    } else if (store.route === "settings" && (forceAll || !store.reportSettings || doSlow)) {
      const [reportSettings, channels] = await Promise.all([
        api.getReportSettings(),
        api.listNotifyChannels()
      ]);
      if (isStale()) return;
      store.reportSettings = reportSettings;
      store.channels = Array.isArray(channels) ? channels : [];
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

  if (!store.user || store.paused) {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
      scheduledIntervalMs = 0;
    }
    return;
  }

  if (pollTimer && scheduledIntervalMs === targetMs) {
    return;
  }
  if (pollTimer) {
    clearInterval(pollTimer);
  }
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
  if (!document.hidden && store.user && !store.paused) {
    refreshData(false);
  }
});
