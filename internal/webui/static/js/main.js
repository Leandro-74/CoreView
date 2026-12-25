import { api, setUnauthorizedHandler } from "./api.js";
import { renderSidebarShell, updateSidebarChrome } from "./components/sidebar.js";
import { showToast } from "./components/toast.js";
import { esc } from "./format.js";
import { getLang, t } from "./i18n.js";
import { refreshData, schedulePoll, stopPolling, store, subscribe } from "./state.js";
import { renderAuthView } from "./views/auth.js";

const VALID_ROUTES = new Set(["overview", "metrics", "timeline", "incidents", "rules", "settings"]);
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

function parseRoute() {
  const raw = window.location.hash.replace(/^#\/?/, "").trim();
  const [seg] = raw.split("/");
  return VALID_ROUTES.has(seg) ? seg : "overview";
}

function navigate(route) {
  const target = VALID_ROUTES.has(route) ? route : "overview";
  if (window.location.hash !== `#/${target}`) {
    window.location.hash = `#/${target}`;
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

function mountShell() {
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
  store.route = parseRoute();
  await loadViews();
  mountShell();
  renderCurrentView(true);
  await refreshData(true);
  schedulePoll();
}

async function bootstrap() {
  document.documentElement.lang = getLang() === "pt-BR" ? "pt-BR" : "en";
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
  const next = parseRoute();
  if (next !== store.route) {
    store.route = next;
    renderCurrentView(true);
    refreshData(true);
  }
});

subscribe(() => {
  if (!store.user || !shellMounted) return;
  const routeChanged = lastRenderedRoute !== store.route;
  lastRenderedRoute = store.route;
  renderCurrentView(routeChanged);
});

bootstrap();
