import { deriveNetworkRates, disposeCharts, renderTimeSeriesChart } from "./charts.js";
import {
  bannerClass,
  copyText,
  esc,
  formatBytes,
  formatCause,
  formatContactBanner,
  formatDateTime,
  formatDurationSeconds,
  formatNumber,
  formatPercent,
  formatRate,
  formatRelative,
  formatSeverity,
  statusPillClass
} from "./format.js";
import { getLang, safeT, setLang, t } from "./i18n.js";
import { deviceClassIcon, icon } from "./icons.js";
import {
  getIntervalSeconds,
  notify,
  refreshData,
  refreshLocalAgent,
  resetStore,
  schedulePoll,
  setLinuxUserMode,
  setSelectedDevice,
  store,
  subscribe,
  togglePaused,
  windowSinceISO
} from "./state.js";
import { bridge, setUnauthorizedHandler } from "./tauri_bridge.js";

const ACCENT_PRESETS = [
  { id: "slate-blue", light: "#4b6fa5", dark: "#6b90c7" },
  { id: "teal", light: "#3d7d7a", dark: "#5ca4a0" },
  { id: "sage", light: "#4b7f5d", dark: "#6da680" },
  { id: "indigo", light: "#5a629d", dark: "#8088c4" },
  { id: "amber", light: "#9a6c34", dark: "#c29152" },
  { id: "rose", light: "#985467", dark: "#bf7689" },
  { id: "graphite", light: "#5c5c5c", dark: "#969696" }
];

const appEl = document.getElementById("app");
const toastRegion = document.getElementById("toast-region");

let pickerOpen = false;
let drawerOpen = false;
let deviceQuery = "";
let loginServerUrl = "";
let loginAllowHttp = false;
let loginUsername = "";
let enrollServerUrl = "";
let enrollCode = "";
let enrollDeviceName = "";
let enrollAllowHttp = false;

function showToast(message, kind = "info") {
  const el = document.createElement("div");
  el.className = `toast ${kind === "error" ? "is-error" : kind === "success" ? "is-success" : ""}`;
  el.textContent = message;
  toastRegion.appendChild(el);
  setTimeout(() => {
    el.remove();
  }, 4200);
}

function getThemePrefs() {
  return window.__coreviewTheme ? window.__coreviewTheme.getPrefs() : {
    theme: "system",
    accent: "slate-blue",
    accentCustom: "#4b6fa5"
  };
}

function applyThemePrefs(next) {
  if (window.__coreviewTheme) {
    window.__coreviewTheme.apply(next);
  }
}

function statusDotClass(state) {
  switch (state) {
    case "online": return "is-online";
    case "late": return "is-late";
    case "unresponsive": return "is-unresponsive";
    case "paused_expected": return "is-paused";
    default: return "is-muted";
  }
}

function stateLabel(state) {
  return safeT(`state.${state}`, state || "unknown");
}

function eventCategory(type) {
  if (["device_seen", "contact_late", "contact_unresponsive", "contact_recovered", "server_correlated_outage"].includes(type)) {
    return "contact";
  }
  if (["reboot_detected", "agent_restarted", "suspend_resumed", "device_revoked"].includes(type)) {
    return "system";
  }
  if (["report_duplicate", "ingest_rejected"].includes(type)) {
    return "ingest";
  }
  if (["maintenance_started", "maintenance_ended"].includes(type)) {
    return "maintenance";
  }
  return "system";
}

function isInputFocusedIn(selector) {
  const active = document.activeElement;
  if (!active) return false;
  const tag = active.tagName;
  if (tag !== "INPUT" && tag !== "TEXTAREA" && tag !== "SELECT") return false;
  const container = document.querySelector(selector);
  return Boolean(container && container.contains(active));
}

function setRoute(route) {
  store.route = route;
  pickerOpen = false;
  drawerOpen = false;
  render();
  if (route === "agent") {
    refreshLocalAgent();
  } else {
    refreshData(true);
  }
}

function renderAuthScreen() {
  disposeCharts(appEl);
  const prefs = getThemePrefs();
  const lang = getLang();
  const serverVal = loginServerUrl || store.session?.server_url || "https://";
  const allowHttp = loginAllowHttp || Boolean(store.session?.allow_plaintext_http);
  const userVal = loginUsername || store.session?.username || "";

  appEl.innerHTML = `
    <div class="auth-page">
      <div class="auth-topbar">
        <div class="brand-lockup">
          <span class="brand-mark brand-mark-sm">${icon("brand")}</span>
          <span>${esc(t("app.name"))}</span>
          <span class="viewer-badge">${esc(t("app.viewer_badge"))}</span>
        </div>
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
          <button type="button" class="btn btn-secondary btn-sm" id="auth-local-agent-btn">
            ${icon("cpu", "icon-sm")}<span>${esc(t("auth.setup_local_btn"))}</span>
          </button>
          <div class="segmented" role="group" aria-label="Language">
            <button type="button" class="segmented-btn ${lang === "en" ? "is-active" : ""}" data-lang="en">EN</button>
            <button type="button" class="segmented-btn ${lang === "pt-BR" ? "is-active" : ""}" data-lang="pt-BR">PT</button>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" id="auth-theme-toggle" title="${esc(t("prefs.theme"))}">
            ${icon(prefs.theme === "dark" ? "moon" : prefs.theme === "light" ? "sun" : "monitor")}
          </button>
        </div>
      </div>

      <div class="auth-center">
        <div class="panel auth-card auth-card-wide">
          <div>
            <div class="auth-brand">
              <span class="brand-mark">${icon("brand")}</span>
              <div>
                <h1 class="auth-title">${esc(t("auth.login_title"))}</h1>
              </div>
            </div>
            <p class="auth-sub">${esc(t("auth.login_sub"))}</p>
          </div>

          <form class="auth-form" id="viewer-login-form">
            <div class="field">
              <label class="field-label" for="login-server">${esc(t("auth.server_url"))}</label>
              <input class="input" id="login-server" type="url" required placeholder="https://coreview.example.com" value="${esc(serverVal)}">
              <span class="field-hint">${esc(t("auth.server_url_hint"))}</span>
            </div>

            <label class="checkbox-row">
              <input type="checkbox" id="login-allow-http" ${allowHttp ? "checked" : ""}>
              <span>${esc(t("auth.allow_http"))}</span>
            </label>

            <div class="field">
              <label class="field-label" for="login-username">${esc(t("auth.username"))}</label>
              <input class="input" id="login-username" type="text" autocomplete="username" required value="${esc(userVal)}">
            </div>

            <div class="field">
              <label class="field-label" for="login-password">${esc(t("auth.password"))}</label>
              <input class="input" id="login-password" type="password" autocomplete="current-password" required>
            </div>

            <div class="field-error" id="login-error" role="alert"></div>

            <button type="submit" class="btn btn-primary" id="login-submit-btn">
              ${esc(t("auth.login_submit"))}
            </button>
          </form>
        </div>
      </div>
    </div>
  `;

  appEl.querySelectorAll("[data-lang]").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLang(btn.dataset.lang);
      render();
    });
  });

  document.getElementById("auth-theme-toggle")?.addEventListener("click", () => {
    const order = ["system", "light", "dark"];
    const p = getThemePrefs();
    const next = order[(order.indexOf(p.theme) + 1) % order.length];
    applyThemePrefs({ ...p, theme: next });
    render();
  });

  document.getElementById("auth-local-agent-btn")?.addEventListener("click", () => {
    store.setupOnlyAgent = true;
    store.route = "agent";
    render();
    refreshLocalAgent();
  });

  const serverInput = document.getElementById("login-server");
  const allowInput = document.getElementById("login-allow-http");
  const userInput = document.getElementById("login-username");
  serverInput?.addEventListener("input", () => { loginServerUrl = serverInput.value; });
  allowInput?.addEventListener("change", () => { loginAllowHttp = allowInput.checked; });
  userInput?.addEventListener("input", () => { loginUsername = userInput.value; });

  document.getElementById("viewer-login-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("login-error");
    const submitBtn = document.getElementById("login-submit-btn");
    const url = serverInput.value.trim();
    const allowHttpFlag = allowInput.checked;
    const username = userInput.value.trim();
    const password = document.getElementById("login-password").value;

    errEl.textContent = "";
    submitBtn.disabled = true;
    submitBtn.textContent = t("auth.signing_in");
    try {
      const sess = await bridge.loginViewer(url, allowHttpFlag, username, password, store.linuxUserMode);
      loginServerUrl = sess.server_url;
      loginAllowHttp = sess.allow_plaintext_http;
      loginUsername = sess.username;
      store.session = sess;
      store.setupOnlyAgent = false;
      store.route = "overview";
      schedulePoll();
      render();
      await Promise.all([refreshData(true), refreshLocalAgent()]);
    } catch (err) {
      errEl.textContent = err.message || "Sign in failed";
      submitBtn.disabled = false;
      submitBtn.textContent = t("auth.login_submit");
    }
  });
}

function renderLocalSetupOnlyShell() {
  disposeCharts(appEl);
  appEl.innerHTML = `
    <div class="auth-page">
      <div class="auth-topbar">
        <div class="brand-lockup">
          <span class="brand-mark brand-mark-sm">${icon("brand")}</span>
          <span>${esc(t("app.name"))}</span>
        </div>
        <button type="button" class="btn btn-primary btn-sm" id="back-to-login-btn">
          ${esc(t("auth.back_to_login"))}
        </button>
      </div>
      <main class="main-content" id="view-root" style="max-width:860px;margin:0 auto;width:100%"></main>
    </div>
  `;
  document.getElementById("back-to-login-btn")?.addEventListener("click", () => {
    store.setupOnlyAgent = false;
    render();
  });
  renderAgentView(document.getElementById("view-root"));
}

function renderDevicePicker() {
  const devices = store.devices || [];
  const onlineCount = devices.filter((d) => d.contact_state === "online").length;
  const active = devices.find((d) => d.id === store.selectedDeviceId);

  const btnTitle = active ? active.name : t("device.all");
  const btnSub = active
    ? `${stateLabel(active.contact_state)} · ${active.last_seen_at ? formatRelative(active.last_seen_at) : t("overview.never_reported")}`
    : devices.length > 0
      ? t("device.all_sub", { online: onlineCount, total: devices.length })
      : t("device.none");
  const dotCls = active ? statusDotClass(active.contact_state) : (onlineCount > 0 ? "is-online" : "is-muted");

  const filtered = devices.filter((d) =>
    !deviceQuery ||
    d.name.toLowerCase().includes(deviceQuery.toLowerCase()) ||
    d.id.toLowerCase().includes(deviceQuery.toLowerCase())
  );

  return `
    <div class="device-picker-wrap">
      <button type="button" class="device-picker-btn" id="device-picker-toggle" aria-expanded="${pickerOpen ? "true" : "false"}" aria-label="${esc(t("device.selector"))}">
        <div class="device-picker-info">
          <span class="status-dot ${dotCls}"></span>
          <div class="device-picker-text">
            <span class="device-picker-name">${esc(btnTitle)}</span>
            <span class="device-picker-sub">${esc(btnSub)}</span>
          </div>
        </div>
        ${icon("chevronDown", "icon-sm")}
      </button>

      ${pickerOpen ? `
        <div class="device-popover" id="device-popover">
          <input type="search" class="input device-search" id="device-search-input" placeholder="${esc(t("device.search"))}" value="${esc(deviceQuery)}">
          <div class="device-option-list">
            <button type="button" class="device-option ${!store.selectedDeviceId ? "is-selected" : ""}" data-pick-device="">
              <span class="status-dot ${onlineCount > 0 ? "is-online" : "is-muted"}"></span>
              <span class="device-option-name">${esc(t("device.all"))}</span>
              <span class="device-option-meta">${onlineCount}/${devices.length}</span>
            </button>
            ${filtered.map((d) => `
              <button type="button" class="device-option ${store.selectedDeviceId === d.id ? "is-selected" : ""}" data-pick-device="${esc(d.id)}">
                <span class="status-dot ${statusDotClass(d.contact_state)}"></span>
                <span class="device-option-name">${esc(d.name)}</span>
                <span class="device-option-meta">${icon(deviceClassIcon(d.device_class), "icon-sm")}</span>
              </button>
            `).join("")}
          </div>
        </div>
      ` : ""}
    </div>
  `;
}

function renderSidebar() {
  const navItems = [
    { id: "overview", icon: "dashboard", label: t("nav.overview") },
    { id: "metrics", icon: "activity", label: t("nav.metrics") },
    { id: "timeline", icon: "clock", label: t("nav.timeline") },
    { id: "incidents", icon: "bell", label: t("nav.incidents"), badge: store.firingBadgeCount },
    { id: "agent", icon: "cpu", label: t("nav.agent") },
    { id: "preferences", icon: "settings", label: t("nav.preferences") }
  ];

  const intervalSec = getIntervalSeconds();
  const syncLabel = store.paused ? t("sync.paused") : t("sync.live", { sec: intervalSec });
  const updatedLabel = store.rateLimited
    ? t("sync.rate_limited")
    : store.lastSyncedAt
      ? t("sync.ago", { ago: formatRelative(store.lastSyncedAt.toISOString()) })
      : t("sync.just_now");

  return `
    <aside class="sidebar" aria-label="${esc(t("nav.overview"))}">
      <div class="sidebar-head">
        <div class="brand-lockup">
          <span class="brand-mark brand-mark-sm">${icon("brand")}</span>
          <span>${esc(t("app.name"))}</span>
        </div>
        <span class="viewer-badge">${esc(t("app.viewer_badge"))}</span>
      </div>

      <div class="sidebar-section">
        ${renderDevicePicker()}
      </div>

      <nav class="nav-list">
        ${navItems.map((item) => `
          <button type="button" class="nav-item ${store.route === item.id ? "is-active" : ""}" data-route="${item.id}">
            ${icon(item.icon)}
            <span>${esc(item.label)}</span>
            ${item.badge > 0 ? `<span class="nav-badge tabular">${item.badge}</span>` : ""}
          </button>
        `).join("")}
      </nav>

      <div class="sidebar-section">
        <button type="button" class="btn btn-secondary btn-sm sidebar-web-btn" id="sidebar-open-web">
          ${icon("externalLink", "icon-sm")}
          <span>${esc(t("nav.web_admin"))}</span>
        </button>
      </div>

      <div class="sidebar-footer">
        <div class="sync-row">
          <div class="sync-status">
            <span class="status-dot ${store.paused ? "is-muted" : store.rateLimited ? "is-late" : "is-online"}"></span>
            <div style="min-width:0">
              <div class="sync-primary tabular">${esc(syncLabel)}</div>
              <div class="sync-secondary">${esc(updatedLabel)}</div>
            </div>
          </div>
          <div class="sync-actions">
            <button type="button" class="btn btn-ghost btn-icon" id="toggle-pause-btn" title="${esc(store.paused ? t("sync.resume") : t("sync.pause"))}">
              ${icon(store.paused ? "play" : "pause", "icon-sm")}
            </button>
            <button type="button" class="btn btn-ghost btn-icon" id="refresh-now-btn" title="${esc(t("sync.refresh_now"))}">
              ${icon("refresh", "icon-sm")}
            </button>
          </div>
        </div>

        <div class="user-row">
          <div style="min-width:0">
            <div class="user-name">${esc(store.session?.username || "")}</div>
            <div class="sync-secondary" style="font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(store.session?.server_url || "")}</div>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" id="logout-btn" title="${esc(t("auth.logout"))}">
            ${icon("logout", "icon-sm")}
          </button>
        </div>
      </div>
    </aside>
  `;
}

function renderWorkspaceShell() {
  appEl.innerHTML = `
    <div class="workspace ${drawerOpen ? "is-drawer-open" : ""}">
      ${renderSidebar()}
      <div class="sidebar-backdrop" id="sidebar-backdrop"></div>
      <div class="main-col">
        <header class="mobile-topbar">
          <button type="button" class="btn btn-ghost btn-icon" id="mobile-menu-btn" aria-label="${esc(t("nav.menu"))}">
            ${icon("menu")}
          </button>
          <div class="brand-lockup">
            <span class="brand-mark brand-mark-sm">${icon("brand")}</span>
            <span>${esc(t("app.name"))}</span>
          </div>
          <span class="viewer-badge">${esc(t("app.viewer_badge"))}</span>
        </header>
        <main class="main-content" id="view-root" tabindex="-1"></main>
      </div>
    </div>
  `;

  bindShellEvents();
  renderCurrentView();
}

function bindShellEvents() {
  document.getElementById("device-picker-toggle")?.addEventListener("click", () => {
    pickerOpen = !pickerOpen;
    renderWorkspaceShell();
    if (pickerOpen) {
      document.getElementById("device-search-input")?.focus();
    }
  });

  const searchInput = document.getElementById("device-search-input");
  searchInput?.addEventListener("input", () => {
    deviceQuery = searchInput.value;
    const caret = searchInput.selectionStart ?? deviceQuery.length;
    renderWorkspaceShell();
    const again = document.getElementById("device-search-input");
    if (again) {
      again.focus();
      again.setSelectionRange(caret, caret);
    }
  });

  appEl.querySelectorAll("[data-pick-device]").forEach((btn) => {
    btn.addEventListener("click", () => {
      pickerOpen = false;
      setSelectedDevice(btn.dataset.pickDevice);
      refreshData(true);
    });
  });

  appEl.querySelectorAll("[data-route]").forEach((btn) => {
    btn.addEventListener("click", () => setRoute(btn.dataset.route));
  });

  document.getElementById("sidebar-open-web")?.addEventListener("click", openWebAdmin);

  document.getElementById("toggle-pause-btn")?.addEventListener("click", () => togglePaused());
  document.getElementById("refresh-now-btn")?.addEventListener("click", () => {
    if (store.route === "agent") refreshLocalAgent();
    else refreshData(true);
  });

  document.getElementById("logout-btn")?.addEventListener("click", async () => {
    try {
      await bridge.logoutViewer();
    } catch (_) {}
    resetStore();
    render();
  });

  document.getElementById("mobile-menu-btn")?.addEventListener("click", () => {
    drawerOpen = !drawerOpen;
    renderWorkspaceShell();
  });
  document.getElementById("sidebar-backdrop")?.addEventListener("click", () => {
    drawerOpen = false;
    renderWorkspaceShell();
  });
}

async function openWebAdmin() {
  try {
    await bridge.openWebAdmin();
  } catch (err) {
    showToast(err.message || "Unable to open browser", "error");
  }
}

function renderReadOnlyNotice() {
  return `
    <div class="notice-banner">
      <span>${esc(t("readonly.notice"))}</span>
      <button type="button" class="btn btn-secondary btn-sm" data-open-web-admin="1">
        ${icon("externalLink", "icon-sm")}<span>${esc(t("nav.web_admin"))}</span>
      </button>
    </div>
  `;
}

function bindOpenWebAdminButtons(container) {
  container.querySelectorAll("[data-open-web-admin]").forEach((btn) => {
    btn.addEventListener("click", openWebAdmin);
  });
}

function renderCurrentView() {
  const root = document.getElementById("view-root");
  if (!root) return;
  disposeCharts(root);

  switch (store.route) {
    case "metrics":
      renderMetricsView(root);
      break;
    case "timeline":
      renderTimelineView(root);
      break;
    case "incidents":
      renderIncidentsView(root);
      break;
    case "agent":
      renderAgentView(root);
      break;
    case "preferences":
      renderPreferencesView(root);
      break;
    case "overview":
    default:
      renderOverviewView(root);
      break;
  }
  bindOpenWebAdminButtons(root);
}

function renderOverviewView(root) {
  const devices = store.devices || [];
  if (!store.selectedDeviceId) {
    const total = devices.length;
    const online = devices.filter((d) => d.contact_state === "online").length;
    const attention = devices.filter((d) => d.contact_state === "late" || d.contact_state === "unresponsive").length;
    const firing = store.firingBadgeCount || 0;

    root.innerHTML = `
      <div class="page-stack">
        <div class="page-head">
          <div>
            <h1 class="page-title">${esc(t("overview.fleet_title"))}</h1>
            <p class="page-subtitle">${esc(t("overview.fleet_sub"))}</p>
          </div>
          <div class="page-actions">
            <button type="button" class="btn btn-secondary btn-sm" id="go-local-agent-btn">
              ${icon("cpu", "icon-sm")}<span>${esc(t("nav.agent"))}</span>
            </button>
          </div>
        </div>

        ${renderReadOnlyNotice()}

        <div class="summary-strip">
          <div class="stat-tile">
            <span class="stat-tile-label">${esc(t("overview.stat_total"))}</span>
            <span class="stat-tile-value tabular">${total}</span>
          </div>
          <div class="stat-tile">
            <span class="stat-tile-label"><span class="status-dot is-online"></span>${esc(t("overview.stat_online"))}</span>
            <span class="stat-tile-value tabular">${online}</span>
          </div>
          <div class="stat-tile">
            <span class="stat-tile-label"><span class="status-dot is-unresponsive"></span>${esc(t("overview.stat_attention"))}</span>
            <span class="stat-tile-value tabular">${attention}</span>
          </div>
          <button type="button" class="stat-tile" id="goto-incidents-tile">
            <span class="stat-tile-label"><span class="status-dot ${firing > 0 ? "is-unresponsive" : "is-muted"}"></span>${esc(t("overview.stat_incidents"))}</span>
            <span class="stat-tile-value tabular">${firing}</span>
          </button>
        </div>

        ${devices.length === 0 ? `
          <div class="panel empty-state">
            <h2 class="empty-title">${esc(t("overview.empty_title"))}</h2>
            <p class="empty-desc">${esc(t("overview.empty_desc"))}</p>
          </div>
        ` : `
          <div class="fleet-cards">
            ${devices.map((d) => `
              <button type="button" class="fleet-card" data-select-device="${esc(d.id)}">
                <div class="fleet-card-head">
                  <div>
                    <div class="fleet-card-name">
                      ${icon(deviceClassIcon(d.device_class))}
                      <span>${esc(d.name)}</span>
                    </div>
                    <div class="field-hint">${esc(safeT(`device.class.${d.device_class}`, d.device_class))}</div>
                  </div>
                  <span class="pill ${statusPillClass(d.contact_state)}">
                    <span class="status-dot ${statusDotClass(d.contact_state)}"></span>
                    ${esc(stateLabel(d.contact_state))}
                  </span>
                </div>
                <div class="field-hint">
                  ${d.last_seen_at
                    ? esc(t("overview.last_seen", { ago: formatRelative(d.last_seen_at) }))
                    : esc(t("overview.never_reported"))}
                </div>
              </button>
            `).join("")}
          </div>
        `}
      </div>
    `;

    document.getElementById("go-local-agent-btn")?.addEventListener("click", () => setRoute("agent"));
    document.getElementById("goto-incidents-tile")?.addEventListener("click", () => setRoute("incidents"));
    root.querySelectorAll("[data-select-device]").forEach((btn) => {
      btn.addEventListener("click", () => {
        setSelectedDevice(btn.dataset.selectDevice);
        refreshData(true);
      });
    });
    return;
  }

  const dev = store.deviceDetail || devices.find((d) => d.id === store.selectedDeviceId);
  if (!dev) {
    root.innerHTML = `<div class="panel empty-state"><div class="boot-spinner"></div></div>`;
    return;
  }
  const rep = dev.latest_report;
  const th = dev.thresholds;
  const thText = th
    ? t("overview.thresholds", {
        late: formatDurationSeconds(th.late_after_seconds),
        unresp: formatDurationSeconds(th.unresponsive_after_seconds),
        alert: formatDurationSeconds(th.alert_after_seconds)
      })
    : "";

  const rates = deriveNetworkRates(store.reports || []);
  const latestRxRate = rates.rxPoints.length ? rates.rxPoints[rates.rxPoints.length - 1].value : null;
  const latestTxRate = rates.txPoints.length ? rates.txPoints[rates.txPoints.length - 1].value : null;

  root.innerHTML = `
    <div class="page-stack">
      <div class="page-head">
        <div>
          <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
            ${icon(deviceClassIcon(dev.device_class), "icon-lg")}
            <h1 class="page-title">${esc(dev.name)}</h1>
            <span class="pill ${statusPillClass(dev.contact_state)}">
              <span class="status-dot ${statusDotClass(dev.contact_state)}"></span>
              ${esc(stateLabel(dev.contact_state))}
            </span>
          </div>
          <p class="page-subtitle">${esc(safeT(`device.class.${dev.device_class}`, dev.device_class))} · ${esc(thText)}</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-secondary btn-sm" id="copy-fp-btn">
            ${icon("copy", "icon-sm")}<span>${esc(t("overview.fingerprint"))}</span>
          </button>
          <button type="button" class="btn btn-secondary btn-sm" id="open-metrics-btn">
            ${icon("activity", "icon-sm")}<span>${esc(t("overview.view_metrics"))}</span>
          </button>
        </div>
      </div>

      <div class="banner ${bannerClass(dev.contact_state)}">
        <span>${esc(formatContactBanner(dev))}</span>
      </div>

      ${!rep ? `
        <div class="panel empty-state">
          <p class="empty-desc">${esc(t("overview.awaiting_report"))}</p>
        </div>
      ` : `
        <div class="metric-grid">
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.cpu"))}</span>
            <span class="metric-value tabular">${esc(formatPercent(rep.cpu_percent))}</span>
            <span class="metric-sub tabular">${String(dev.device_class || "").startsWith("android_") && rep.cpu_percent === undefined ? esc(t("overview.cpu_android_restricted")) : (rep.load_avg_1 !== undefined ? `${esc(t("overview.load"))}: ${formatNumber(rep.load_avg_1, 2)}` : "")}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.memory"))}</span>
            <span class="metric-value tabular">${esc(formatPercent(rep.memory_percent))}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.disk"))}</span>
            <span class="metric-value tabular">${esc(formatPercent(rep.disk_percent))}</span>
            <span class="metric-sub tabular">${rep.disk_used_bytes !== undefined && rep.disk_total_bytes !== undefined ? `${formatBytes(rep.disk_used_bytes)} / ${formatBytes(rep.disk_total_bytes)}` : ""}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.network"))}</span>
            <span class="metric-value tabular">${latestRxRate !== null ? `${esc(formatRate(latestRxRate))}` : esc(t("overview.not_reported"))}</span>
            <span class="metric-sub tabular">${rep.network_rx_bytes !== undefined ? esc(t("overview.network_total", { rx: formatBytes(rep.network_rx_bytes), tx: formatBytes(rep.network_tx_bytes) })) : ""}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.uptime"))}</span>
            <span class="metric-value tabular">${esc(formatDurationSeconds(rep.uptime_seconds))}</span>
          </div>
          ${rep.battery_percent !== undefined ? `
            <div class="panel metric-cell">
              <span class="metric-label">${esc(t("overview.battery"))}</span>
              <span class="metric-value tabular">${esc(formatPercent(rep.battery_percent))}</span>
            </div>
          ` : ""}
        </div>

        <h2 class="section-title">${esc(t("overview.recent_charts"))}</h2>
        <div class="charts-grid">
          <div id="ov-chart-cpu"></div>
          <div id="ov-chart-mem"></div>
        </div>
      `}

      <div style="display:flex;align-items:center;justify-content:space-between;gap:12px">
        <h2 class="section-title">${esc(t("overview.recent_timeline"))}</h2>
        <button type="button" class="btn btn-ghost btn-sm" id="open-timeline-btn">${esc(t("overview.view_timeline"))}</button>
      </div>
      <div class="panel">
        ${renderTimelineList(store.timeline || [])}
      </div>
    </div>
  `;

  document.getElementById("copy-fp-btn")?.addEventListener("click", async () => {
    if (await copyText(dev.fingerprint || "")) {
      showToast(t("overview.copied"), "success");
    }
  });
  document.getElementById("open-metrics-btn")?.addEventListener("click", () => setRoute("metrics"));
  document.getElementById("open-timeline-btn")?.addEventListener("click", () => setRoute("timeline"));

  if (rep) {
    const reports = store.reports || [];
    const ts = (r) => r.ingested_at || r.collected_at;
    renderTimeSeriesChart(document.getElementById("ov-chart-cpu"), {
      title: t("overview.cpu"),
      series: [{ name: "CPU", color: "var(--accent)", points: reports.filter((r) => typeof r.cpu_percent === "number").map((r) => ({ at: ts(r), value: r.cpu_percent })) }],
      formatValue: (v) => `${formatNumber(v, 1)}%`,
      yMin: 0,
      yMax: 100
    });
    renderTimeSeriesChart(document.getElementById("ov-chart-mem"), {
      title: t("overview.memory"),
      series: [{ name: "Memory", color: "var(--accent)", points: reports.filter((r) => typeof r.memory_percent === "number").map((r) => ({ at: ts(r), value: r.memory_percent })) }],
      formatValue: (v) => `${formatNumber(v, 1)}%`,
      yMin: 0,
      yMax: 100
    });
  }
}

function renderMetricsView(root) {
  if (!store.selectedDeviceId) {
    root.innerHTML = `
      <div class="panel empty-state">
        <h2 class="empty-title">${esc(t("metrics.pick_device"))}</h2>
        <p class="empty-desc">${esc(t("metrics.pick_device_desc"))}</p>
      </div>
    `;
    return;
  }
  const windows = ["15m", "1h", "6h", "24h", "7d"];
  const reports = store.reports || [];
  const ts = (r) => r.ingested_at || r.collected_at;
  const rates = deriveNetworkRates(reports);
  const hasBattery = reports.some((r) => typeof r.battery_percent === "number");
  const hasLoad = reports.some((r) => typeof r.load_avg_1 === "number");

  root.innerHTML = `
    <div class="page-stack">
      <div class="page-head">
        <div>
          <h1 class="page-title">${esc(t("metrics.title"))}</h1>
          <p class="page-subtitle">${esc(t("metrics.samples", { count: reports.length }))}</p>
        </div>
        <div class="segmented" role="group" aria-label="${esc(t("metrics.range_label"))}">
          ${windows.map((w) => `
            <button type="button" class="segmented-btn ${store.reportsWindow === w ? "is-active" : ""}" data-win="${w}">${w}</button>
          `).join("")}
        </div>
      </div>

      <div class="charts-grid">
        <div id="m-chart-cpu"></div>
        <div id="m-chart-mem"></div>
        <div id="m-chart-disk"></div>
        <div id="m-chart-net"></div>
        ${hasLoad ? `<div id="m-chart-load"></div>` : ""}
        ${hasBattery ? `<div id="m-chart-batt"></div>` : ""}
      </div>
    </div>
  `;

  root.querySelectorAll("[data-win]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.reportsWindow = btn.dataset.win;
      store.reports = [];
      render();
      refreshData(true);
    });
  });

  renderTimeSeriesChart(document.getElementById("m-chart-cpu"), {
    title: t("overview.cpu"),
    series: [{ name: "CPU", color: "var(--accent)", points: reports.filter((r) => typeof r.cpu_percent === "number").map((r) => ({ at: ts(r), value: r.cpu_percent })) }],
    formatValue: (v) => `${formatNumber(v, 1)}%`,
    yMin: 0,
    yMax: 100
  });
  renderTimeSeriesChart(document.getElementById("m-chart-mem"), {
    title: t("overview.memory"),
    series: [{ name: "Memory", color: "var(--accent)", points: reports.filter((r) => typeof r.memory_percent === "number").map((r) => ({ at: ts(r), value: r.memory_percent })) }],
    formatValue: (v) => `${formatNumber(v, 1)}%`,
    yMin: 0,
    yMax: 100
  });
  renderTimeSeriesChart(document.getElementById("m-chart-disk"), {
    title: t("overview.disk"),
    series: [{ name: "Disk", color: "var(--accent)", points: reports.filter((r) => typeof r.disk_percent === "number").map((r) => ({ at: ts(r), value: r.disk_percent })) }],
    formatValue: (v) => `${formatNumber(v, 1)}%`,
    yMin: 0,
    yMax: 100
  });
  renderTimeSeriesChart(document.getElementById("m-chart-net"), {
    title: t("overview.network"),
    series: [
      { name: t("metrics.rx"), color: "var(--accent)", points: rates.rxPoints },
      { name: t("metrics.tx"), color: "var(--chart-secondary)", points: rates.txPoints }
    ],
    formatValue: (v) => formatRate(v),
    yMin: 0
  });
  if (hasLoad) {
    renderTimeSeriesChart(document.getElementById("m-chart-load"), {
      title: t("overview.load"),
      series: [{ name: "Load", color: "var(--accent)", points: reports.filter((r) => typeof r.load_avg_1 === "number").map((r) => ({ at: ts(r), value: r.load_avg_1 })) }],
      formatValue: (v) => formatNumber(v, 2),
      yMin: 0
    });
  }
  if (hasBattery) {
    renderTimeSeriesChart(document.getElementById("m-chart-batt"), {
      title: t("overview.battery"),
      series: [{ name: "Battery", color: "var(--accent)", points: reports.filter((r) => typeof r.battery_percent === "number").map((r) => ({ at: ts(r), value: r.battery_percent })) }],
      formatValue: (v) => `${formatNumber(v, 1)}%`,
      yMin: 0,
      yMax: 100
    });
  }
}

function renderTimelineList(events) {
  if (!events || events.length === 0) {
    return `
      <div class="empty-state" style="padding:28px 16px">
        <p class="empty-desc">${esc(t("timeline.empty_title"))}</p>
      </div>
    `;
  }
  return [...events].reverse().map((ev) => {
    const segCause = ev.data?.segment_cause || ev.cause;
    const segConf = ev.data?.segment_confidence || ev.cause_confidence;
    const reason = ev.data?.reason;
    return `
      <div class="timeline-item">
        <div class="timeline-icon">${icon("clock", "icon-sm")}</div>
        <div class="timeline-body">
          <div class="timeline-head">
            <span class="timeline-title">${esc(safeT(`timeline.ev.${ev.type}`, ev.type))}</span>
            <span class="timeline-time tabular">${esc(formatDateTime(ev.at))}</span>
          </div>
          <div class="timeline-meta">
            ${segCause ? `<span class="pill">${esc(formatCause(segCause, segConf))}</span>` : ""}
            ${reason ? `<span class="pill">${esc(String(reason))}</span>` : ""}
          </div>
        </div>
      </div>
    `;
  }).join("");
}

function renderTimelineView(root) {
  if (!store.selectedDeviceId) {
    root.innerHTML = `
      <div class="panel empty-state">
        <h2 class="empty-title">${esc(t("timeline.pick_device"))}</h2>
        <p class="empty-desc">${esc(t("metrics.pick_device_desc"))}</p>
      </div>
    `;
    return;
  }
  const windows = ["1h", "6h", "24h", "7d", "30d"];
  const cats = ["all", "contact", "system", "ingest", "maintenance"];
  const filtered = (store.timeline || []).filter((ev) =>
    store.timelineCategory === "all" || eventCategory(ev.type) === store.timelineCategory
  );

  root.innerHTML = `
    <div class="page-stack">
      <div class="page-head">
        <div>
          <h1 class="page-title">${esc(t("timeline.title"))}</h1>
          <p class="page-subtitle">${esc(t("timeline.sub"))}</p>
        </div>
        <div class="page-actions">
          <div class="segmented" role="group" aria-label="${esc(t("timeline.window_label"))}">
            ${windows.map((w) => `<button type="button" class="segmented-btn ${store.timelineWindow === w ? "is-active" : ""}" data-tl-win="${w}">${w}</button>`).join("")}
          </div>
          <div class="segmented" role="group" aria-label="${esc(t("timeline.category_label"))}">
            ${cats.map((c) => `<button type="button" class="segmented-btn ${store.timelineCategory === c ? "is-active" : ""}" data-tl-cat="${c}">${esc(t(`timeline.filter_${c}`))}</button>`).join("")}
          </div>
        </div>
      </div>

      ${(store.timeline || []).length >= 1000 ? `<div class="notice-banner">${esc(t("timeline.capped"))}</div>` : ""}

      <div class="panel">
        ${renderTimelineList(filtered)}
      </div>
    </div>
  `;

  root.querySelectorAll("[data-tl-win]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.timelineWindow = btn.dataset.tlWin;
      render();
      refreshData(true);
    });
  });
  root.querySelectorAll("[data-tl-cat]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.timelineCategory = btn.dataset.tlCat;
      render();
    });
  });
}

function renderIncidentsView(root) {
  const states = ["all", "firing", "pending", "resolved"];
  const scopes = ["all", "selected"];
  const devicesById = new Map((store.devices || []).map((d) => [d.id, d.name]));
  const list = store.incidents || [];

  root.innerHTML = `
    <div class="page-stack">
      <div class="page-head">
        <div>
          <h1 class="page-title">${esc(t("incidents.title"))}</h1>
          <p class="page-subtitle">${esc(t("incidents.sub"))}</p>
        </div>
        <div class="page-actions">
          <div class="segmented">
            ${states.map((st) => `<button type="button" class="segmented-btn ${store.incidentFilter === st ? "is-active" : ""}" data-inc-state="${st}">${esc(t(`incidents.state_${st}`))}</button>`).join("")}
          </div>
          ${store.selectedDeviceId ? `
            <div class="segmented">
              ${scopes.map((sc) => `<button type="button" class="segmented-btn ${store.incidentScope === sc ? "is-active" : ""}" data-inc-scope="${sc}">${esc(t(`incidents.scope_${sc}`))}</button>`).join("")}
            </div>
          ` : ""}
        </div>
      </div>

      ${renderReadOnlyNotice()}

      <div class="panel">
        ${list.length === 0 ? `
          <div class="empty-state">
            <h2 class="empty-title">${esc(t("incidents.empty_title"))}</h2>
            <p class="empty-desc">${esc(t("incidents.empty_desc"))}</p>
          </div>
        ` : list.map((inc) => `
          <div class="timeline-item">
            <div class="timeline-icon">${icon("alertTriangle", "icon-sm")}</div>
            <div class="timeline-body">
              <div class="timeline-head">
                <span class="timeline-title">${esc(inc.rule_name)} · ${esc(devicesById.get(inc.device_id) || inc.device_id)}</span>
                <span class="timeline-time tabular">${esc(t("incidents.since", { time: formatDateTime(inc.first_seen_at) }))}</span>
              </div>
              <div class="timeline-meta">
                <span class="pill ${inc.state === "firing" ? "pill-unresponsive" : inc.state === "pending" ? "pill-late" : "pill-online"}">${esc(inc.state)}</span>
                <span class="pill">${esc(formatSeverity(inc.severity))}</span>
                ${typeof inc.value === "number" ? `<span class="pill tabular">${esc(t("incidents.value", { val: formatNumber(inc.value, 2) }))}</span>` : ""}
                ${inc.acked_at ? `<span class="pill pill-online">${esc(t("incidents.acked"))}</span>` : ""}
                ${inc.snooze_until ? `<span class="pill pill-paused">${esc(t("incidents.snoozed_until", { time: formatDateTime(inc.snooze_until) }))}</span>` : ""}
                ${inc.silence_until ? `<span class="pill pill-paused">${esc(t("incidents.silenced_until", { time: formatDateTime(inc.silence_until) }))}</span>` : ""}
              </div>
            </div>
          </div>
        `).join("")}
      </div>
    </div>
  `;

  root.querySelectorAll("[data-inc-state]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.incidentFilter = btn.dataset.incState;
      render();
      refreshData(true);
    });
  });
  root.querySelectorAll("[data-inc-scope]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.incidentScope = btn.dataset.incScope;
      render();
      refreshData(true);
    });
  });
}

function renderAgentView(root) {
  const st = store.localAgent;
  const isLinux = !st || st.platform === "linux";
  const defaultServer = enrollServerUrl || st?.server_url || store.session?.server_url || "https://";
  const defaultAllowHttp = enrollAllowHttp || Boolean(store.session?.allow_plaintext_http);

  root.innerHTML = `
    <div class="page-stack">
      <div class="page-head">
        <div>
          <h1 class="page-title">${esc(t("agent.title"))}</h1>
          <p class="page-subtitle">${esc(t("agent.sub"))}</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-secondary btn-sm" id="agent-refresh-btn">
            ${icon("refresh", "icon-sm")}<span>${esc(t("agent.refresh"))}</span>
          </button>
        </div>
      </div>

      ${isLinux ? `
        <div class="panel" style="padding:14px 16px;display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
          <span class="field-label">${esc(t("agent.mode_label"))}</span>
          <div class="segmented">
            <button type="button" class="segmented-btn ${store.linuxUserMode ? "is-active" : ""}" data-agent-mode="user">${esc(t("agent.mode_user"))}</button>
            <button type="button" class="segmented-btn ${!store.linuxUserMode ? "is-active" : ""}" data-agent-mode="system">${esc(t("agent.mode_system"))}</button>
          </div>
        </div>
      ` : ""}

      <div class="panel" style="padding:18px;display:flex;flex-direction:column;gap:14px">
        <h2 class="section-title">${esc(t("agent.status_heading"))}</h2>
        ${!st ? `<div class="boot-spinner"></div>` : `
          <div class="kv-grid">
            <div class="kv-item">
              <span class="kv-label">${esc(t("agent.platform"))}</span>
              <span class="kv-value">${esc(st.platform)}</span>
            </div>
            <div class="kv-item">
              <span class="kv-label">${esc(t("agent.service_status"))}</span>
              <span class="kv-value">${esc(st.service_status)}</span>
            </div>
            <div class="kv-item">
              <span class="kv-label">${esc(t("agent.enrollment"))}</span>
              <span class="kv-value">${esc(st.enrolled ? t("agent.enrolled") : t("agent.not_enrolled"))}</span>
            </div>
            <div class="kv-item">
              <span class="kv-label">${esc(t("agent.binary"))}</span>
              <span class="kv-value mono">${esc(st.binary_path || t("agent.binary_missing"))}</span>
            </div>
            <div class="kv-item">
              <span class="kv-label">${esc(t("agent.data_dir"))}</span>
              <span class="kv-value mono">${esc(st.data_dir)}</span>
            </div>
            ${st.device_id ? `
              <div class="kv-item">
                <span class="kv-label">${esc(t("agent.device_id"))}</span>
                <span class="kv-value mono">${esc(st.device_id)}</span>
              </div>
              <div class="kv-item">
                <span class="kv-label">${esc(t("agent.server"))}</span>
                <span class="kv-value mono">${esc(st.server_url || "")}</span>
              </div>
            ` : ""}
          </div>
        `}
      </div>

      <div class="panel" style="padding:18px;display:flex;flex-direction:column;gap:14px">
        <div>
          <h2 class="section-title">${esc(t("agent.enroll_heading"))}</h2>
          <p class="page-subtitle">${esc(t("agent.enroll_desc"))}</p>
        </div>
        <form id="local-enroll-form" class="auth-form">
          <div class="form-grid-2">
            <div class="field">
              <label class="field-label" for="enroll-server">${esc(t("auth.server_url"))}</label>
              <input class="input" id="enroll-server" type="url" required value="${esc(defaultServer)}">
            </div>
            <div class="field">
              <label class="field-label" for="enroll-name">${esc(t("agent.device_name"))}</label>
              <input class="input" id="enroll-name" type="text" placeholder="${esc(t("agent.device_name_placeholder"))}" value="${esc(enrollDeviceName)}">
            </div>
          </div>
          <div class="field">
            <label class="field-label" for="enroll-code">${esc(t("agent.code"))}</label>
            <input class="input mono" id="enroll-code" type="password" required placeholder="${esc(t("agent.code_placeholder"))}" value="${esc(enrollCode)}">
          </div>
          <label class="checkbox-row">
            <input type="checkbox" id="enroll-allow-http" ${defaultAllowHttp ? "checked" : ""}>
            <span>${esc(t("auth.allow_http"))}</span>
          </label>
          <div class="field-error" id="enroll-error" role="alert"></div>
          <div>
            <button type="submit" class="btn btn-primary" id="enroll-submit-btn" ${!st || !st.binary_path ? "disabled" : ""}>
              ${esc(t("agent.enroll_btn"))}
            </button>
          </div>
        </form>
      </div>

      <div class="panel" style="padding:18px;display:flex;flex-direction:column;gap:14px">
        <div>
          <h2 class="section-title">${esc(t("agent.service_heading"))}</h2>
          <p class="page-subtitle">${esc(t("agent.service_desc"))}</p>
        </div>
        <div style="display:flex;gap:10px;flex-wrap:wrap">
          <button type="button" class="btn btn-primary" id="service-install-btn" ${!st || !st.binary_path || !st.enrolled ? "disabled" : ""}>
            ${esc(t("agent.install_btn"))}
          </button>
          <button type="button" class="btn btn-danger" id="service-uninstall-btn" ${!st || !st.binary_path ? "disabled" : ""}>
            ${esc(t("agent.uninstall_btn"))}
          </button>
        </div>
      </div>
    </div>
  `;

  document.getElementById("agent-refresh-btn")?.addEventListener("click", () => refreshLocalAgent());

  root.querySelectorAll("[data-agent-mode]").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLinuxUserMode(btn.dataset.agentMode === "user");
      refreshLocalAgent();
    });
  });

  const srvIn = document.getElementById("enroll-server");
  const nameIn = document.getElementById("enroll-name");
  const codeIn = document.getElementById("enroll-code");
  const httpIn = document.getElementById("enroll-allow-http");
  srvIn?.addEventListener("input", () => { enrollServerUrl = srvIn.value; });
  nameIn?.addEventListener("input", () => { enrollDeviceName = nameIn.value; });
  codeIn?.addEventListener("input", () => { enrollCode = codeIn.value; });
  httpIn?.addEventListener("change", () => { enrollAllowHttp = httpIn.checked; });

  document.getElementById("local-enroll-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("enroll-error");
    const btn = document.getElementById("enroll-submit-btn");
    errEl.textContent = "";
    btn.disabled = true;
    btn.textContent = t("agent.enrolling");
    try {
      const updated = await bridge.enrollLocalAgent(
        srvIn.value.trim(),
        codeIn.value.trim(),
        nameIn.value.trim() || null,
        store.linuxUserMode,
        httpIn.checked
      );
      enrollCode = "";
      store.localAgent = updated;
      showToast(t("agent.enroll_ok"), "success");
      render();
    } catch (err) {
      errEl.textContent = err.message || "Enrollment failed";
      btn.disabled = false;
      btn.textContent = t("agent.enroll_btn");
    }
  });

  document.getElementById("service-install-btn")?.addEventListener("click", async () => {
    try {
      store.localAgent = await bridge.installLocalService(store.linuxUserMode);
      showToast(t("agent.service_installed"), "success");
      render();
    } catch (err) {
      showToast(err.message || "Service install failed", "error");
    }
  });

  document.getElementById("service-uninstall-btn")?.addEventListener("click", async () => {
    try {
      store.localAgent = await bridge.uninstallLocalService(store.linuxUserMode);
      showToast(t("agent.service_uninstalled"), "success");
      render();
    } catch (err) {
      showToast(err.message || "Service uninstall failed", "error");
    }
  });
}

function renderPreferencesView(root) {
  const prefs = getThemePrefs();
  const lang = getLang();
  const isDark = document.documentElement.getAttribute("data-theme") === "dark";

  root.innerHTML = `
    <div class="page-stack">
      <div class="page-head">
        <div>
          <h1 class="page-title">${esc(t("prefs.title"))}</h1>
          <p class="page-subtitle">${esc(t("prefs.sub"))}</p>
        </div>
      </div>

      <div class="panel" style="padding:18px;display:flex;flex-direction:column;gap:14px">
        <h2 class="section-title">${esc(t("prefs.web_admin_title"))}</h2>
        <p class="page-subtitle">${esc(t("prefs.web_admin_desc"))}</p>
        <div>
          <button type="button" class="btn btn-primary" data-open-web-admin="1">
            ${icon("externalLink", "icon-sm")}<span>${esc(t("nav.web_admin"))}</span>
          </button>
        </div>
      </div>

      <div class="panel" style="padding:18px;display:flex;flex-direction:column;gap:18px">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
          <div>
            <div class="field-label">${esc(t("prefs.theme"))}</div>
            <div class="field-hint">${esc(t("prefs.theme_desc"))}</div>
          </div>
          <div class="segmented">
            ${["system", "light", "dark"].map((m) => `
              <button type="button" class="segmented-btn ${prefs.theme === m ? "is-active" : ""}" data-theme-mode="${m}">${esc(t(`prefs.${m}`))}</button>
            `).join("")}
          </div>
        </div>

        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
          <div>
            <div class="field-label">${esc(t("prefs.accent"))}</div>
            <div class="field-hint">${esc(t("prefs.accent_desc"))}</div>
          </div>
          <div class="swatch-grid">
            ${ACCENT_PRESETS.map((p) => {
              const hex = isDark ? p.dark : p.light;
              return `<button type="button" class="swatch-btn ${prefs.accent === p.id ? "is-active" : ""}" data-accent-id="${p.id}" style="background:${hex}" title="${esc(p.id)}">${prefs.accent === p.id ? icon("check", "icon-sm") : ""}</button>`;
            }).join("")}
            <input type="color" id="custom-accent-input" value="${esc(prefs.accentCustom)}" title="${esc(t("prefs.custom"))}" style="width:28px;height:28px;border:0;padding:0;background:transparent;cursor:pointer">
          </div>
        </div>

        <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
          <div>
            <div class="field-label">${esc(t("prefs.language"))}</div>
            <div class="field-hint">${esc(t("prefs.language_desc"))}</div>
          </div>
          <div class="segmented">
            <button type="button" class="segmented-btn ${lang === "en" ? "is-active" : ""}" data-pref-lang="en">English</button>
            <button type="button" class="segmented-btn ${lang === "pt-BR" ? "is-active" : ""}" data-pref-lang="pt-BR">Português</button>
          </div>
        </div>
      </div>

      <div class="panel" style="padding:18px;display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
        <div>
          <h2 class="section-title">${esc(t("prefs.session_title"))}</h2>
          <p class="page-subtitle">${store.session
            ? esc(t("prefs.session_desc", { user: store.session.username, server: store.session.server_url }))
            : esc(t("prefs.not_signed_in"))}</p>
        </div>
        ${store.session ? `
          <button type="button" class="btn btn-danger" id="prefs-logout-btn">
            ${icon("logout", "icon-sm")}<span>${esc(t("auth.logout"))}</span>
          </button>
        ` : ""}
      </div>
    </div>
  `;

  root.querySelectorAll("[data-theme-mode]").forEach((btn) => {
    btn.addEventListener("click", () => {
      applyThemePrefs({ ...getThemePrefs(), theme: btn.dataset.themeMode });
      render();
    });
  });

  root.querySelectorAll("[data-accent-id]").forEach((btn) => {
    btn.addEventListener("click", () => {
      applyThemePrefs({ ...getThemePrefs(), accent: btn.dataset.accentId });
      render();
    });
  });

  const colorIn = document.getElementById("custom-accent-input");
  colorIn?.addEventListener("input", () => {
    applyThemePrefs({ ...getThemePrefs(), accent: "custom", accentCustom: colorIn.value });
  });

  root.querySelectorAll("[data-pref-lang]").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLang(btn.dataset.prefLang);
      render();
    });
  });

  document.getElementById("prefs-logout-btn")?.addEventListener("click", async () => {
    try {
      await bridge.logoutViewer();
    } catch (_) {}
    resetStore();
    render();
  });
}

function render() {
  if (store.setupOnlyAgent && (!store.session || !store.session.has_token)) {
    renderLocalSetupOnlyShell();
    return;
  }
  if (!store.session || !store.session.has_token) {
    renderAuthScreen();
    return;
  }
  if (isInputFocusedIn("#view-root") || isInputFocusedIn("#device-popover")) {
    return;
  }
  renderWorkspaceShell();
}

async function boot() {
  document.documentElement.lang = getLang();
  setUnauthorizedHandler(() => {
    resetStore();
    render();
  });
  subscribe(() => render());

  try {
    const saved = await bridge.getSavedSession();
    if (saved) {
      loginServerUrl = saved.server_url || "";
      loginAllowHttp = Boolean(saved.allow_plaintext_http);
      loginUsername = saved.username || "";
      if (typeof saved.user_mode === "boolean") {
        setLinuxUserMode(saved.user_mode);
      }
      if (saved.has_token) {
        try {
          await bridge.checkViewerSession();
          store.session = saved;
          schedulePoll();
        } catch (err) {
          if (err.status === 401 || err.status === 403) {
            await bridge.logoutViewer().catch(() => {});
          } else {
            // Keep session on transient offline startup so dashboard retries automatically.
            store.session = saved;
            schedulePoll();
          }
        }
      }
    }
  } catch (err) {
    console.error("boot session check failed", err);
  }

  render();
  if (store.session && store.session.has_token) {
    await Promise.all([refreshData(true), refreshLocalAgent()]);
  }
}

boot();
