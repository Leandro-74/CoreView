import { esc, formatRelative } from "../format.js";
import { safeT, t } from "../i18n.js";
import { icon } from "../icons.js";
import {
  getIntervalSeconds,
  refreshData,
  routeHref,
  setSelectedDevice,
  store,
  togglePaused
} from "../state.js";

let popoverEl = null;
let popoverTrigger = null;
let popoverSearch = "";

export function closePopover(restoreFocus = false) {
  if (popoverEl) {
    popoverEl.remove();
    popoverEl = null;
  }
  if (popoverTrigger) {
    popoverTrigger.setAttribute("aria-expanded", "false");
    if (restoreFocus) popoverTrigger.focus();
    popoverTrigger = null;
  }
}

function fleetDotState(devices) {
  if (devices.length === 0) return "unknown_never_seen";
  if (devices.some((d) => d.contact_state === "unresponsive")) return "unresponsive";
  if (devices.some((d) => d.contact_state === "late")) return "late";
  if (devices.some((d) => d.contact_state === "online")) return "online";
  return "unknown_never_seen";
}

function activeSelectionMeta() {
  const devices = store.devices || [];
  const selected = devices.find((d) => d.id === store.selectedDeviceId);
  if (selected) {
    return {
      dot: selected.contact_state,
      name: selected.name,
      sub: safeT(`state.${selected.contact_state}`, selected.contact_state)
    };
  }
  const activeCount = devices.filter((d) => d.contact_state === "online").length;
  return {
    dot: fleetDotState(devices),
    name: t("device.all"),
    sub: devices.length === 0
      ? t("device.none")
      : t("device.all_sub", { online: activeCount, total: devices.length })
  };
}

function openPopover(anchorBtn, onAddDevice, onNavigate) {
  if (popoverEl) {
    closePopover(false);
    return;
  }
  popoverTrigger = anchorBtn;
  anchorBtn.setAttribute("aria-expanded", "true");
  const rect = anchorBtn.getBoundingClientRect();
  const pop = document.createElement("div");
  pop.id = "device-popover";
  pop.className = "device-popover";
  pop.setAttribute("role", "listbox");
  pop.setAttribute("aria-label", t("device.selector"));
  pop.style.left = `${Math.max(8, rect.left)}px`;
  pop.style.top = `${Math.min(window.innerHeight - 120, rect.bottom + 6)}px`;
  pop.style.width = `${Math.max(264, rect.width + 20)}px`;

  const renderList = () => {
    const devices = store.devices || [];
    const activeCount = devices.filter((d) => d.contact_state === "online").length;
    const filter = popoverSearch.trim().toLowerCase();
    const filtered = filter
      ? devices.filter((d) => d.name.toLowerCase().includes(filter))
      : devices;

    const listHost = pop.querySelector(".device-popover-list");
    if (!listHost) return;

    const allRow = `
      <button type="button" class="device-option ${store.selectedDeviceId === "" ? "is-selected" : ""}" data-dev-id="" role="option" aria-selected="${store.selectedDeviceId === "" ? "true" : "false"}">
        <span class="device-option-main">
          <span class="status-dot ${fleetDotState(devices)}"></span>
          <span class="device-picker-text">
            <span class="device-option-name">${esc(t("device.all"))}</span>
            <span class="device-option-sub">${esc(t("device.all_sub", { online: activeCount, total: devices.length }))}</span>
          </span>
        </span>
        ${store.selectedDeviceId === "" ? icon("check", "icon-sm") : ""}
      </button>
    `;

    const devRows = filtered.map((d) => `
      <button type="button" class="device-option ${store.selectedDeviceId === d.id ? "is-selected" : ""}" data-dev-id="${esc(d.id)}" role="option" aria-selected="${store.selectedDeviceId === d.id ? "true" : "false"}">
        <span class="device-option-main">
          <span class="status-dot ${esc(d.contact_state)}"></span>
          <span class="device-picker-text">
            <span class="device-option-name" translate="no">${esc(d.name)}</span>
            <span class="device-option-sub">${esc(safeT(`state.${d.contact_state}`, d.contact_state))}</span>
          </span>
        </span>
        ${store.selectedDeviceId === d.id ? icon("check", "icon-sm") : ""}
      </button>
    `).join("");

    listHost.innerHTML = allRow + devRows;
    listHost.querySelectorAll("[data-dev-id]").forEach((opt) => {
      opt.addEventListener("click", () => {
        const nextId = opt.dataset.devId;
        closePopover(true);
        setSelectedDevice(nextId);
        if (store.route === "settings") {
          onNavigate("overview");
        } else {
          refreshData(true);
        }
      });
    });
  };

  pop.innerHTML = `
    ${store.devices.length > 5 ? `
      <div class="device-popover-search">
        <input class="input input-sm" type="search" name="device_filter" autocomplete="off" spellcheck="false" aria-label="${esc(t("device.search"))}" placeholder="${esc(t("device.search"))}" value="${esc(popoverSearch)}">
      </div>
    ` : ""}
    <div class="device-popover-list"></div>
    <div class="device-popover-foot">
      <button type="button" class="btn btn-secondary btn-sm" style="width:100%" id="popover-add-device">
        ${icon("plus", "icon-sm")}
        <span>${esc(t("device.add"))}</span>
      </button>
    </div>
  `;

  document.body.appendChild(pop);
  popoverEl = pop;
  renderList();

  pop.addEventListener("keydown", (e) => {
    const items = Array.from(pop.querySelectorAll(".device-option"));
    if (!items.length) return;
    const idx = items.indexOf(document.activeElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[(idx + 1) % items.length].focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[(idx <= 0 ? items.length - 1 : idx - 1)].focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0].focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1].focus();
    }
  });

  const searchInput = pop.querySelector('input[type="search"]');
  if (searchInput) {
    searchInput.focus();
    searchInput.addEventListener("input", () => {
      popoverSearch = searchInput.value;
      renderList();
    });
  } else {
    (pop.querySelector(".device-option.is-selected") || pop.querySelector(".device-option"))?.focus();
  }

  pop.querySelector("#popover-add-device")?.addEventListener("click", () => {
    closePopover(false);
    onAddDevice();
  });
}

document.addEventListener("click", (e) => {
  if (!popoverEl) return;
  if (popoverEl.contains(e.target)) return;
  if (e.target.closest("#device-picker-trigger")) return;
  closePopover(false);
});

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && popoverEl) closePopover(true);
});

export function renderSidebarShell(root, { onNavigate, onAddDevice, onLogout }) {
  const navItems = [
    { id: "overview", icon: "dashboard", label: t("nav.overview") },
    { id: "metrics", icon: "activity", label: t("nav.metrics") },
    { id: "timeline", icon: "clock", label: t("nav.timeline") },
    { id: "incidents", icon: "bell", label: t("nav.incidents"), badge: store.firingBadgeCount },
    { id: "rules", icon: "shield", label: t("nav.rules") }
  ];

  const meta = activeSelectionMeta();
  const username = store.user ? store.user.username : "";
  const initials = (username[0] || "C").toUpperCase();
  const syncText = store.rateLimited
    ? t("sync.rate_limited")
    : store.paused
      ? t("sync.paused")
      : t("sync.live", { sec: getIntervalSeconds() });

  root.innerHTML = `
    <div class="workspace" id="workspace-shell">
      <div class="sidebar-backdrop" id="sidebar-backdrop"></div>
      <aside class="sidebar" aria-label="${esc(t("nav.primary_label"))}">
        <div class="sidebar-head">
          <a href="${esc(routeHref("overview"))}" class="brand-lockup" id="brand-link" style="text-decoration:none" translate="no">
            <span class="brand-mark brand-mark-sm">${icon("brand")}</span>
            <span>CoreView</span>
          </a>
        </div>

        <div class="sidebar-section">
          <div class="device-picker-wrap">
            <button type="button" class="device-picker-btn" id="device-picker-trigger" aria-haspopup="listbox" aria-expanded="false" aria-controls="device-popover" aria-label="${esc(t("device.selector"))}">
              <span class="device-picker-info">
                <span class="status-dot ${esc(meta.dot)}" id="picker-dot"></span>
                <span class="device-picker-text">
                  <span class="device-picker-name" id="picker-name" translate="no">${esc(meta.name)}</span>
                  <span class="device-picker-meta" id="picker-sub">${esc(meta.sub)}</span>
                </span>
              </span>
              ${icon("chevronDown", "icon-sm")}
            </button>
          </div>
        </div>

        <nav class="sidebar-nav" id="sidebar-nav" aria-label="${esc(t("nav.main_sections"))}">
          ${navItems.map((item) => {
            const active = store.route === item.id;
            return `
            <a href="${esc(routeHref(item.id))}" class="nav-item ${active ? "is-active" : ""}" data-nav="${esc(item.id)}" ${active ? 'aria-current="page"' : ""}>
              <span class="nav-item-left">
                ${icon(item.icon)}
                <span>${esc(item.label)}</span>
              </span>
              ${item.badge > 0 ? `<span class="nav-badge tabular" id="incidents-nav-badge">${item.badge}</span>` : ""}
            </a>
            `;
          }).join("")}
        </nav>

        <div class="sidebar-foot">
          <div class="sync-bar">
            <span id="sync-status-label" title="${store.lastSyncedAt ? esc(formatRelative(store.lastSyncedAt)) : ""}">${esc(syncText)}</span>
            <div class="sync-actions">
              <button type="button" class="btn btn-ghost btn-icon" id="sync-pause-btn" title="${esc(store.paused ? t("sync.resume") : t("sync.pause"))}" aria-label="${esc(store.paused ? t("sync.resume") : t("sync.pause"))}">
                ${icon(store.paused ? "play" : "pause", "icon-sm")}
              </button>
              <button type="button" class="btn btn-ghost btn-icon" id="sync-now-btn" title="${esc(t("sync.refresh_now"))}" aria-label="${esc(t("sync.refresh_now"))}">
                ${icon("refresh", "icon-sm")}
              </button>
            </div>
          </div>

          <div class="account-bar">
            <div class="account-user">
              <span class="account-avatar" aria-hidden="true">${esc(initials)}</span>
              <span class="account-name" translate="no">${esc(username)}</span>
            </div>
            <div class="account-actions">
              <a href="${esc(routeHref("settings"))}" class="btn btn-ghost btn-icon gear-btn ${store.route === "settings" ? "is-active" : ""}" id="settings-gear-btn" title="${esc(t("nav.settings"))}" aria-label="${esc(t("nav.settings"))}" ${store.route === "settings" ? 'aria-current="page"' : ""}>
                ${icon("settings")}
              </a>
              <button type="button" class="btn btn-ghost btn-icon" id="logout-btn" title="${esc(t("auth.logout"))}" aria-label="${esc(t("auth.logout"))}">
                ${icon("logout", "icon-sm")}
              </button>
            </div>
          </div>
        </div>
      </aside>

      <div class="main-shell">
        <header class="mobile-topbar">
          <button type="button" class="btn btn-ghost btn-icon" id="mobile-menu-btn" aria-label="${esc(t("nav.menu"))}">
            ${icon("menu")}
          </button>
          <div class="device-picker-info" style="justify-content:center">
            <span class="status-dot ${esc(meta.dot)}" id="mobile-dot"></span>
            <span class="device-picker-name" id="mobile-name" translate="no">${esc(meta.name)}</span>
          </div>
          <a href="${esc(routeHref("settings"))}" class="btn btn-ghost btn-icon gear-btn ${store.route === "settings" ? "is-active" : ""}" id="mobile-gear-btn" aria-label="${esc(t("nav.settings"))}" ${store.route === "settings" ? 'aria-current="page"' : ""}>
            ${icon("settings")}
          </a>
        </header>
        <main class="main-content" id="view-root" tabindex="-1"></main>
      </div>
    </div>
  `;

  const workspace = root.querySelector("#workspace-shell");
  const toggleDrawer = (open) => workspace?.classList.toggle("is-drawer-open", open);

  root.querySelector("#mobile-menu-btn")?.addEventListener("click", () => toggleDrawer(true));
  root.querySelector("#sidebar-backdrop")?.addEventListener("click", () => toggleDrawer(false));

  const trigger = root.querySelector("#device-picker-trigger");
  trigger?.addEventListener("click", () => openPopover(trigger, onAddDevice, onNavigate));

  root.querySelectorAll("[data-nav], #settings-gear-btn, #mobile-gear-btn, #brand-link").forEach((link) => {
    link.addEventListener("click", () => toggleDrawer(false));
  });

  root.querySelector("#sync-pause-btn")?.addEventListener("click", () => togglePaused());
  root.querySelector("#sync-now-btn")?.addEventListener("click", () => refreshData(true));
  root.querySelector("#logout-btn")?.addEventListener("click", onLogout);
}

export function updateSidebarChrome(root) {
  const meta = activeSelectionMeta();
  const dot = root.querySelector("#picker-dot");
  const name = root.querySelector("#picker-name");
  const sub = root.querySelector("#picker-sub");
  const mDot = root.querySelector("#mobile-dot");
  const mName = root.querySelector("#mobile-name");

  if (dot) dot.className = `status-dot ${meta.dot}`;
  if (name) name.textContent = meta.name;
  if (sub) sub.textContent = meta.sub;
  if (mDot) mDot.className = `status-dot ${meta.dot}`;
  if (mName) mName.textContent = meta.name;

  root.querySelectorAll("[data-nav]").forEach((link) => {
    const id = link.dataset.nav;
    const isIncidents = id === "incidents";
    const active = store.route === id;
    link.classList.toggle("is-active", active);
    link.setAttribute("href", routeHref(id));
    if (active) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
    if (isIncidents) {
      let badge = link.querySelector("#incidents-nav-badge");
      if (store.firingBadgeCount > 0) {
        if (!badge) {
          badge = document.createElement("span");
          badge.id = "incidents-nav-badge";
          badge.className = "nav-badge tabular";
          link.appendChild(badge);
        }
        badge.textContent = String(store.firingBadgeCount);
      } else if (badge) {
        badge.remove();
      }
    }
  });

  for (const gearId of ["#settings-gear-btn", "#mobile-gear-btn"]) {
    const gear = root.querySelector(gearId);
    if (!gear) continue;
    const isSettings = store.route === "settings";
    gear.classList.toggle("is-active", isSettings);
    gear.setAttribute("href", routeHref("settings"));
    if (isSettings) gear.setAttribute("aria-current", "page");
    else gear.removeAttribute("aria-current");
  }

  const brand = root.querySelector("#brand-link");
  if (brand) brand.setAttribute("href", routeHref("overview"));

  const syncLabel = root.querySelector("#sync-status-label");
  if (syncLabel) {
    syncLabel.title = store.lastSyncedAt ? formatRelative(store.lastSyncedAt) : "";
    syncLabel.textContent = store.rateLimited
      ? t("sync.rate_limited")
      : store.paused
        ? t("sync.paused")
        : t("sync.live", { sec: getIntervalSeconds() });
  }
  const pauseBtn = root.querySelector("#sync-pause-btn");
  if (pauseBtn) {
    const label = store.paused ? t("sync.resume") : t("sync.pause");
    pauseBtn.title = label;
    pauseBtn.setAttribute("aria-label", label);
    pauseBtn.innerHTML = icon(store.paused ? "play" : "pause", "icon-sm");
  }
}
