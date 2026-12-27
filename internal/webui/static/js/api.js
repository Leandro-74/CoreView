export class ApiError extends Error {
  constructor(status, message) {
    super(message || `HTTP ${status}`);
    this.status = status;
  }
}

let unauthorizedHandler = null;

export function setUnauthorizedHandler(fn) {
  unauthorizedHandler = fn;
}

const REQUEST_TIMEOUT_MS = 30000;

async function request(method, path, body, opts = {}) {
  const headers = {
    "X-CoreView-Request": "1"
  };
  const init = {
    method,
    headers,
    credentials: "same-origin",
    // A hung request must not wedge login or polling forever.
    signal: typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function"
      ? AbortSignal.timeout(REQUEST_TIMEOUT_MS)
      : undefined
  };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }

  const res = await fetch(path, init);
  const text = await res.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch (_) {
      data = null;
    }
  }

  if (!res.ok) {
    if (res.status === 401 && !opts.ignoreUnauthorized && unauthorizedHandler) {
      unauthorizedHandler();
    }
    const msg = (data && data.error) || res.statusText || "request failed";
    throw new ApiError(res.status, msg);
  }
  return data;
}

function query(params) {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params || {})) {
    if (v !== undefined && v !== null && v !== "") {
      sp.set(k, String(v));
    }
  }
  const s = sp.toString();
  return s ? `?${s}` : "";
}

export const api = {
  authStatus: () => request("GET", "/api/v1/auth/status", undefined, { ignoreUnauthorized: true }),
  me: () => request("GET", "/api/v1/auth/me", undefined, { ignoreUnauthorized: true }),
  setup: (username, password, adminToken) => request("POST", "/api/v1/auth/setup", { username, password, admin_token: adminToken }, { ignoreUnauthorized: true }),
  login: (username, password) => request("POST", "/api/v1/auth/login", { username, password }, { ignoreUnauthorized: true }),
  logout: () => request("POST", "/api/v1/auth/logout", undefined, { ignoreUnauthorized: true }),
  // ignoreUnauthorized: a wrong current password also returns 401, and
  // must surface as an inline form error, not a global logout bounce.
  changePassword: (current_password, new_password) => request("POST", "/api/v1/auth/password", { current_password, new_password }, { ignoreUnauthorized: true }),

  listDevices: (state) => request("GET", `/api/v1/devices${query({ state })}`),
  getDevice: (id) => request("GET", `/api/v1/devices/${encodeURIComponent(id)}`),
  getReports: (id, params) => request("GET", `/api/v1/devices/${encodeURIComponent(id)}/reports${query(params)}`),
  getTimeline: (id, params) => request("GET", `/api/v1/devices/${encodeURIComponent(id)}/timeline${query(params)}`),
  getDeviceExtensions: (id) => request("GET", `/api/v1/devices/${encodeURIComponent(id)}/extensions`),
  getDeviceWidgets: (id) => request("GET", `/api/v1/devices/${encodeURIComponent(id)}/widgets`),
  saveDeviceWidgets: (id, layout) => request("PUT", `/api/v1/admin/devices/${encodeURIComponent(id)}/widgets`, { layout }),
  resetDeviceWidgets: (id) => request("DELETE", `/api/v1/admin/devices/${encodeURIComponent(id)}/widgets`),

  createEnrollment: () => request("POST", "/api/v1/admin/enrollments"),
  revokeDevice: (id) => request("POST", `/api/v1/admin/devices/${encodeURIComponent(id)}/revoke`),
  setDeviceClass: (id, device_class) => request("PUT", `/api/v1/admin/devices/${encodeURIComponent(id)}/class`, { device_class }),
  getSettings: () => request("GET", "/api/v1/admin/settings"),
  putSettings: (report_interval_seconds) => request("PUT", "/api/v1/admin/settings", { report_interval_seconds }),
  getReportSettings: () => request("GET", "/api/v1/admin/report-settings"),
  putReportSettings: (payload) => request("PUT", "/api/v1/admin/report-settings", payload),

  listRules: () => request("GET", "/api/v1/alert-rules"),
  createRule: (payload) => request("POST", "/api/v1/alert-rules", payload),
  updateRule: (id, payload) => request("PUT", `/api/v1/alert-rules/${encodeURIComponent(id)}`, payload),
  deleteRule: (id) => request("DELETE", `/api/v1/alert-rules/${encodeURIComponent(id)}`),

  listIncidents: (params) => request("GET", `/api/v1/incidents${query(params)}`),
  ackIncident: (id) => request("POST", `/api/v1/incidents/${encodeURIComponent(id)}/ack`),
  snoozeIncident: (id, until, reason) => request("POST", `/api/v1/incidents/${encodeURIComponent(id)}/snooze`, { until, reason }),
  silenceIncident: (id, until, reason) => request("POST", `/api/v1/incidents/${encodeURIComponent(id)}/silence`, { until, reason }),

  listNotifyChannels: () => request("GET", "/api/v1/notify/channels"),
  testNotifyChannel: (type) => request("POST", `/api/v1/notify/channels/${encodeURIComponent(type)}/test`)
};
