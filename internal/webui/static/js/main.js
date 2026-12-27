import { api, setUnauthorizedHandler } from "./api.js";
import { disposeCharts } from "./charts.js";
import { closePopover, renderSidebarShell, updateSidebarChrome } from "./components/sidebar.js";
import { showToast } from "./components/toast.js";
import { esc } from "./format.js";
import { getLang, t } from "./i18n.js";
import {
  refreshData,
  resetStore,
  routeHref,
  schedulePoll,
  stopPolling,
  store,
  subscribe
} from "./state.js";
import { renderAuthView } from "./views/auth.js";

const VALID_ROUTES = new Set(["overview", "timeline", "incidents", "rules", "settings"]);
const VALID_METRICS_WIN = new Set(["15m", "1h", "6h", "24h", "7d"]);
const VALID_TL_WIN = new Set(["24h", "7d", "30d", "all"]);
const VALID_TL_CAT = new Set(["all", "contact", "system", "ingest", "maintenance"]);
const VALID_INC_STATE = new Set(["all", "firing", "pending", "resolved"]);
const VALID_INC_SCOPE = new Set(["all", "selected"]);
const VALID_SETTINGS_TAB = new Set(["appearance", "collection", "notifications", "reports", "devices", "account"]);

const appRoot = document.getElementById("app");

let shellMounted = false;
let lastRenderedRoute = "";
let viewModules = null;

async function loadViews() {
  if (viewModules) return viewModules;
  const safeImport = async (path, fallbackTitle) => {
    try {
      return await import(path);
    } catch (_) {
      return {
        render: (el) => {
          el.innerHTML = `
            <div class="page-head"><div><h1 class="page-title">${esc(fallbackTitle)}</h1></div></div>
            <div class="panel panel-pad"><p class="section-subtitle">${esc(t("common.loading"))}</p></div>
          `;
        }
      };
    }
  };

  const [overview, timeline, incidents, rules, settings, modals] = await Promise.all([
    safeImport("./views/overview.js", t("nav.overview")),
    safeImport("./views/timeline.js", t("nav.timeline")),
    safeImport("./views/incidents.js", t("nav.incidents")),
    safeImport("./views/rules.js", t("nav.rules")),
    safeImport("./views/settings.js", t("nav.settings")),
    safeImport("./components/modals.js", "")
  ]);
  viewModules = { overview, timeline, incidents, rules, settings, modals };
  return viewModules;
}

function applyHashState() {
  const raw = window.location.hash.replace(/^#\/?/, "").trim();
  const qIdx = raw.indexOf("?");
  const rawSeg = (qIdx >= 0 ? raw.slice(0, qIdx) : raw).split("/")[0];
  const seg = rawSeg === "metrics" ? "overview" : rawSeg;
  const params = new URLSearchParams(qIdx >= 0 ? raw.slice(qIdx + 1) : "");

  store.route = VALID_ROUTES.has(seg) ? seg : "overview";

  // Assign every route param (resetting absent/invalid ones to their
  // defaults) before touching the selected device: setSelectedDevice
  // rewrites the hash from the store, so running it first would
  // clobber params that are not parsed yet.
  if (store.route === "overview") {
    const win = params.get("win");
    store.reportsWindow = win && VALID_METRICS_WIN.has(win) ? win : "15m";
  } else if (store.route === "timeline") {
    const win = params.get("win");
    const cat = params.get("cat");
    store.timelineWindow = win && VALID_TL_WIN.has(win) ? win : "24h";
    store.timelineCategory = cat && VALID_TL_CAT.has(cat) ? cat : "all";
  } else if (store.route === "incidents") {
    const st = params.get("state");
    const sc = params.get("scope");
    store.incidentFilter = st && VALID_INC_STATE.has(st) ? st : "all";
    store.incidentScope = sc && VALID_INC_SCOPE.has(sc) ? sc : "all";
  } else if (store.route === "settings") {
    const tab = params.get("tab");
    store.settingsTab = tab && VALID_SETTINGS_TAB.has(tab) ? tab : "appearance";
  }

  const routesWithDevice = store.route === "overview" ||
    store.route === "timeline" || store.route === "incidents";
  let nextDev = store.selectedDeviceId;
  if (params.has("device")) {
    nextDev = params.get("device") || "";
  } else if (routesWithDevice && window.location.hash) {
    nextDev = "";
  }
  if (nextDev !== store.selectedDeviceId) {
    store.selectedDeviceId = nextDev;
    try { localStorage.setItem("coreview.selectedDeviceId", nextDev); } catch (_) {}
    store.deviceDetail = null;
    store.deviceWidgets = null;
    store.editingWidgets = false;
    store.reports = [];
    store.reportsMeta = { deviceId: "", window: store.reportsWindow };
    store.timeline = [];
  }
}

function navigate(route, overrides = {}) {
  const normalized = route === "metrics" ? "overview" : route;
  const target = VALID_ROUTES.has(normalized) ? normalized : "overview";
  const nextHash = routeHref(target, overrides);
  if (window.location.hash !== nextHash) {
    window.location.hash = nextHash;
  } else {
    store.route = target;
    renderCurrentView(true);
    refreshData(true);
  }
}

function openEnrollModal() {
  if (viewModules && viewModules.modals && typeof viewModules.modals.openEnrollDialog === "function") {
    viewModules.modals.openEnrollDialog({
      onDone: () => refreshData(true)
    });
  } else {
    showToast(t("common.loading"));
  }
}

async function handleLogout() {
  viewModules?.modals?.closeDialog?.();
  stopPolling();
  try {
    await api.logout();
  } catch (_) {}
  resetStore();
  shellMounted = false;
  await bootstrap();
}

function syncSkipLinkText() {
  const skip = document.getElementById("skip-link");
  if (skip) skip.textContent = t("nav.skip");
}

function mountShell() {
  syncSkipLinkText();
  renderSidebarShell(appRoot, {
    onNavigate: navigate,
    onAddDevice: openEnrollModal,
    onLogout: handleLogout
  });
  shellMounted = true;
}

function renderCurrentView(routeChanged = false) {
  if (!shellMounted || !viewModules) return;
  updateSidebarChrome(appRoot);
  const viewHost = appRoot.querySelector("#view-root");
  if (!viewHost) return;

  const mod = viewModules[store.route];
  if (!mod) return;

  // Polls re-render the view every report interval; preserve keyboard
  // focus, active text selection, hovered chart tooltips, and busy
  // buttons so background ticks never interrupt interaction.
  const active = document.activeElement;
  const activeInView = Boolean(active && viewHost.contains(active));
  if (!routeChanged) {
    if (store.route === "overview" && store.editingWidgets) {
      return;
    }
    if (activeInView && (active.tagName === "INPUT" || active.tagName === "TEXTAREA" || active.tagName === "SELECT")) {
      return;
    }
    const sel = window.getSelection?.();
    if (sel && !sel.isCollapsed && sel.anchorNode && viewHost.contains(sel.anchorNode)) {
      return;
    }
    if (viewHost.querySelector(".chart-tooltip.is-visible") || viewHost.querySelector('[data-busy="true"]')) {
      return;
    }
  }
  const focusId = activeInView && active.id ? active.id : "";
  let selStart = null;
  let selEnd = null;
  if (activeInView && (active.tagName === "INPUT" || active.tagName === "TEXTAREA")) {
    try {
      selStart = active.selectionStart;
      selEnd = active.selectionEnd;
    } catch (_) {}
  }

  disposeCharts(viewHost);
  if (typeof mod.render === "function") {
    mod.render(viewHost, {
      routeChanged,
      onNavigate: navigate,
      onAddDevice: openEnrollModal,
      onShellRefresh: () => {
        shellMounted = false;
        mountShell();
        renderCurrentView(true);
      }
    });
  }
  lastRenderedRoute = store.route;

  if (focusId) {
    const el = document.getElementById(focusId);
    if (el && viewHost.contains(el)) {
      el.focus();
      if (selStart !== null && typeof el.setSelectionRange === "function") {
        try { el.setSelectionRange(selStart, selEnd); } catch (_) {}
      }
    }
  }
}

async function enterDashboard(user) {
  store.user = user;
  applyHashState();
  await loadViews();
  mountShell();
  renderCurrentView(true);
  await refreshData(true);
  schedulePoll();
}

async function bootstrap() {
  document.documentElement.lang = getLang() === "pt-BR" ? "pt-BR" : "en";
  syncSkipLinkText();
  stopPolling();
  closePopover(false);
  shellMounted = false;

  try {
    const me = await api.me();
    await enterDashboard(me);
    return;
  } catch (_) {
    store.user = null;
  }

  let setupRequired = false;
  try {
    const status = await api.authStatus();
    setupRequired = Boolean(status && status.setup_required);
  } catch (_) {}
  store.setupRequired = setupRequired;

  renderAuthView(appRoot, {
    setupRequired,
    onAuthenticated: async (user, opts) => {
      if (opts && opts.reloadStatus) {
        await bootstrap();
        return;
      }
      await enterDashboard(user);
    }
  });
}

setUnauthorizedHandler(() => {
  if (store.user) {
    viewModules?.modals?.closeDialog?.();
    resetStore();
    bootstrap();
  }
});

window.addEventListener("hashchange", () => {
  if (!store.user) return;
  const prevRoute = store.route;
  const prevTab = store.settingsTab;
  const prevDev = store.selectedDeviceId;
  applyHashState();
  const changed = prevRoute !== store.route || prevTab !== store.settingsTab || prevDev !== store.selectedDeviceId;
  renderCurrentView(changed);
  refreshData(true);
});

subscribe(() => {
  if (!store.user || !shellMounted) return;
  renderCurrentView(lastRenderedRoute !== store.route);
});

// Back/forward-cache restores can resurrect a stale dashboard
// snapshot (possibly with a since-killed session); force a refresh
// so a dead session bounces to the auth screen via the 401 handler.
window.addEventListener("pageshow", (e) => {
  if (e.persisted && store.user) refreshData(true);
});

// The skip link must move focus into the app without changing the
// hash: "#view-root" would otherwise be parsed as a route by
// applyHashState and bounce the user to the overview.
document.getElementById("skip-link")?.addEventListener("click", (e) => {
  e.preventDefault();
  document.getElementById("view-root")?.focus();
});

bootstrap().catch((err) => {
  console.error("bootstrap failed", err);
  appRoot.innerHTML = `<div class="panel panel-pad"><p class="section-subtitle">${esc(t("common.unknown_error"))}</p></div>`;
});
