import { api, setUnauthorizedHandler } from "./api.js";
import { renderSidebarShell, updateSidebarChrome } from "./components/sidebar.js";
import { showToast } from "./components/toast.js";
import { esc } from "./format.js";
import { getLang, t } from "./i18n.js";
import {
  refreshData,
  routeHref,
  schedulePoll,
  setSelectedDevice,
  stopPolling,
  store,
  subscribe
} from "./state.js";
import { renderAuthView } from "./views/auth.js";

const VALID_ROUTES = new Set(["overview", "metrics", "timeline", "incidents", "rules", "settings"]);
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

  const [overview, metrics, timeline, incidents, rules, settings, modals] = await Promise.all([
    safeImport("./views/overview.js", t("nav.overview")),
    safeImport("./views/metrics.js", t("nav.metrics")),
    safeImport("./views/timeline.js", t("nav.timeline")),
    safeImport("./views/incidents.js", t("nav.incidents")),
    safeImport("./views/rules.js", t("nav.rules")),
    safeImport("./views/settings.js", t("nav.settings")),
    safeImport("./components/modals.js", "")
  ]);
  viewModules = { overview, metrics, timeline, incidents, rules, settings, modals };
  return viewModules;
}

function applyHashState() {
  const raw = window.location.hash.replace(/^#\/?/, "").trim();
  const qIdx = raw.indexOf("?");
  const seg = (qIdx >= 0 ? raw.slice(0, qIdx) : raw).split("/")[0];
  const params = new URLSearchParams(qIdx >= 0 ? raw.slice(qIdx + 1) : "");

  store.route = VALID_ROUTES.has(seg) ? seg : "overview";

  if (params.has("device")) {
    const dev = params.get("device") || "";
    if (dev !== store.selectedDeviceId) {
      setSelectedDevice(dev);
    }
  }
  if (store.route === "metrics") {
    const win = params.get("win");
    if (win && VALID_METRICS_WIN.has(win)) store.reportsWindow = win;
  } else if (store.route === "timeline") {
    const win = params.get("win");
    const cat = params.get("cat");
    if (win && VALID_TL_WIN.has(win)) store.timelineWindow = win;
    if (cat && VALID_TL_CAT.has(cat)) store.timelineCategory = cat;
  } else if (store.route === "incidents") {
    const st = params.get("state");
    const sc = params.get("scope");
    if (st && VALID_INC_STATE.has(st)) store.incidentFilter = st;
    if (sc && VALID_INC_SCOPE.has(sc)) store.incidentScope = sc;
  } else if (store.route === "settings") {
    const tab = params.get("tab");
    if (tab && VALID_SETTINGS_TAB.has(tab)) store.settingsTab = tab;
  }
}

function navigate(route, overrides = {}) {
  const target = VALID_ROUTES.has(route) ? route : "overview";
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
  stopPolling();
  try {
    await api.logout();
  } catch (_) {}
  store.user = null;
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
    store.user = null;
    bootstrap();
  }
});

window.addEventListener("hashchange", () => {
  if (!store.user) return;
  const prevRoute = store.route;
  const prevTab = store.settingsTab;
  applyHashState();
  const changed = prevRoute !== store.route || prevTab !== store.settingsTab;
  renderCurrentView(changed);
  refreshData(true);
});

subscribe(() => {
  if (!store.user || !shellMounted) return;
  const routeChanged = lastRenderedRoute !== store.route;
  lastRenderedRoute = store.route;
  renderCurrentView(routeChanged);
});

bootstrap();
