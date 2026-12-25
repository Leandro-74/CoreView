import { api, ApiError } from "./api.js";

const REFRESH_KEY = "coreview.refreshMs";
const DEVICE_KEY = "coreview.selectedDeviceId";

function readStoredNumber(key, fallback) {
  try {
    const raw = localStorage.getItem(key);
    if (raw === null) return fallback;
    const n = Number(raw);
    return Number.isFinite(n) && n >= 0 ? n : fallback;
  } catch (_) {
    return fallback;
  }
}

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
  reportsWindow: "15m",
  timeline: [],
  timelineWindow: "24h",
  incidents: [],
  incidentFilter: "all",
  incidentScope: "all",
  firingBadgeCount: 0,
  rules: [],
  settings: null,
  reportSettings: null,
  channels: [],
  refreshMs: readStoredNumber(REFRESH_KEY, 5000),
  paused: false,
  lastSyncedAt: null,
  rateLimited: false,
  loading: false
};

const listeners = new Set();
let pollTimer = null;
let inFlight = false;

export function subscribe(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function notify() {
  for (const fn of listeners) {
    fn(store);
  }
}

export function setSelectedDevice(id) {
  store.selectedDeviceId = id || "";
  try {
    localStorage.setItem(DEVICE_KEY, store.selectedDeviceId);
  } catch (_) {}
  store.deviceDetail = null;
  store.reports = [];
  store.timeline = [];
  notify();
}

export function setRefreshMs(ms) {
  store.refreshMs = Number(ms);
  try {
    localStorage.setItem(REFRESH_KEY, String(store.refreshMs));
  } catch (_) {}
  schedulePoll();
  notify();
}

export function togglePaused() {
  store.paused = !store.paused;
  schedulePoll();
  notify();
}

export function windowSinceISO(winKey) {
  const now = Date.now();
  const map = {
    "15m": 15 * 60 * 1000,
    "1h": 60 * 60 * 1000,
    "6h": 6 * 60 * 60 * 1000,
    "24h": 24 * 60 * 60 * 1000,
    "7d": 7 * 24 * 60 * 60 * 1000,
    "30d": 30 * 24 * 60 * 60 * 1000
  };
  const ms = map[winKey];
  return ms ? new Date(now - ms).toISOString() : "";
}

export async function refreshData(forceAll = false) {
  if (!store.user || inFlight) return;
  inFlight = true;
  try {
    const [devices, firingIncidents] = await Promise.all([
      api.listDevices(),
      api.listIncidents({ state: "firing", limit: 200 })
    ]);
    store.devices = Array.isArray(devices) ? devices : [];
    const firingList = Array.isArray(firingIncidents) ? firingIncidents : [];
    store.firingBadgeCount = firingList.filter((i) => !i.acked_at).length;

    if (store.selectedDeviceId && !store.devices.some((d) => d.id === store.selectedDeviceId)) {
      store.selectedDeviceId = "";
      try { localStorage.setItem(DEVICE_KEY, ""); } catch (_) {}
    }

    const activeId = store.selectedDeviceId;

    if (store.route === "overview") {
      if (activeId) {
        const since15m = windowSinceISO("15m");
        const [detail, reports, timeline] = await Promise.all([
          api.getDevice(activeId),
          api.getReports(activeId, { since: since15m, order: "asc", limit: 300 }),
          api.getTimeline(activeId, { limit: 15 })
        ]);
        store.deviceDetail = detail;
        store.reports = Array.isArray(reports) ? reports : [];
        store.timeline = Array.isArray(timeline) ? timeline : [];
      } else {
        store.incidents = firingList;
      }
    } else if (store.route === "metrics" && activeId) {
      const since = windowSinceISO(store.reportsWindow);
      const [detail, reports] = await Promise.all([
        api.getDevice(activeId),
        api.getReports(activeId, { since, order: "asc", limit: 2000 })
      ]);
      store.deviceDetail = detail;
      store.reports = Array.isArray(reports) ? reports : [];
    } else if (store.route === "timeline" && activeId) {
      const since = windowSinceISO(store.timelineWindow);
      const timeline = await api.getTimeline(activeId, { since, limit: 1000 });
      store.timeline = Array.isArray(timeline) ? timeline : [];
    } else if (store.route === "incidents") {
      const params = { limit: 500 };
      if (store.incidentFilter !== "all") params.state = store.incidentFilter;
      if (store.incidentScope === "selected" && activeId) params.device_id = activeId;
      store.incidents = (await api.listIncidents(params)) || [];
    } else if (store.route === "rules" && (forceAll || store.rules.length === 0)) {
      store.rules = (await api.listRules()) || [];
    } else if (store.route === "settings" && (forceAll || !store.settings)) {
      const [settings, reportSettings, channels] = await Promise.all([
        api.getSettings(),
        api.getReportSettings(),
        api.listNotifyChannels()
      ]);
      store.settings = settings;
      store.reportSettings = reportSettings;
      store.channels = Array.isArray(channels) ? channels : [];
    }

    store.rateLimited = false;
    store.lastSyncedAt = new Date();
  } catch (err) {
    if (err instanceof ApiError && err.status === 429) {
      store.rateLimited = true;
    } else if (!(err instanceof ApiError && err.status === 401)) {
      console.error("sync error", err);
    }
  } finally {
    inFlight = false;
    store.loading = false;
    notify();
  }
}

export function schedulePoll() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
  if (!store.user || store.paused || store.refreshMs <= 0) return;
  const interval = store.rateLimited ? Math.max(store.refreshMs * 3, 15000) : store.refreshMs;
  pollTimer = setInterval(() => {
    if (!document.hidden) {
      refreshData(false);
    }
  }, interval);
}

export function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && store.user && !store.paused && store.refreshMs > 0) {
    refreshData(false);
  }
});
