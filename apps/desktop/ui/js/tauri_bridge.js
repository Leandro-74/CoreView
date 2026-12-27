export class ApiError extends Error {
  constructor(status, message) {
    super(message || `HTTP ${status}`);
    this.status = status || 0;
  }
}

let unauthorizedHandler = null;

export function setUnauthorizedHandler(fn) {
  unauthorizedHandler = fn;
}

function getInvoke() {
  const fn = window.__TAURI__?.core?.invoke;
  if (typeof fn !== "function") {
    throw new ApiError(0, "Tauri IPC bridge unavailable");
  }
  return fn;
}

async function invokeCmd(cmd, args = {}, opts = {}) {
  const invoke = getInvoke();
  try {
    return await invoke(cmd, args);
  } catch (err) {
    const status = typeof err === "object" && err !== null && typeof err.status === "number"
      ? err.status
      : 0;
    const message = typeof err === "string"
      ? err
      : (err && err.message) ? err.message : String(err || "request failed");
    if (status === 401 && !opts.ignoreUnauthorized && unauthorizedHandler) {
      unauthorizedHandler();
    }
    throw new ApiError(status, message);
  }
}

export const bridge = {
  getSavedSession: () => invokeCmd("get_saved_session", {}, { ignoreUnauthorized: true }),
  loginViewer: (serverUrl, allowPlaintextHttp, username, password, userMode) =>
    invokeCmd(
      "login_viewer",
      {
        serverUrl,
        allowPlaintextHttp,
        username,
        password,
        userMode
      },
      { ignoreUnauthorized: true }
    ),
  logoutViewer: () => invokeCmd("logout_viewer", {}, { ignoreUnauthorized: true }),
  checkViewerSession: () => invokeCmd("check_viewer_session", {}, { ignoreUnauthorized: true }),
  getViewerConfig: () => invokeCmd("get_viewer_config"),
  listDevices: (state = null) => invokeCmd("list_devices", { state }),
  getDevice: (id) => invokeCmd("get_device", { id }),
  getDeviceWidgets: (id) => invokeCmd("get_device_widgets", { id }),
  getDeviceReports: (id, params = {}) =>
    invokeCmd("get_device_reports", {
      id,
      since: params.since ?? null,
      order: params.order ?? null,
      limit: params.limit ?? null
    }),
  getDeviceTimeline: (id, params = {}) =>
    invokeCmd("get_device_timeline", {
      id,
      since: params.since ?? null,
      order: params.order ?? null,
      limit: params.limit ?? null
    }),
  listIncidents: (params = {}) =>
    invokeCmd("list_incidents", {
      state: params.state ?? null,
      deviceId: params.device_id ?? null,
      limit: params.limit ?? null
    }),

  getLocalAgentStatus: (userMode) =>
    invokeCmd("get_local_agent_status", { userMode }, { ignoreUnauthorized: true }),
  enrollLocalAgent: (serverUrl, code, deviceName, userMode, allowPlaintextHttp) =>
    invokeCmd(
      "enroll_local_agent",
      {
        serverUrl,
        code,
        deviceName: deviceName || null,
        userMode,
        allowPlaintextHttp
      },
      { ignoreUnauthorized: true }
    ),
  installLocalService: (userMode) =>
    invokeCmd("install_local_service", { userMode }, { ignoreUnauthorized: true }),
  uninstallLocalService: (userMode) =>
    invokeCmd("uninstall_local_service", { userMode }, { ignoreUnauthorized: true }),
  openWebAdmin: () => invokeCmd("open_web_admin", {}, { ignoreUnauthorized: true })
};
