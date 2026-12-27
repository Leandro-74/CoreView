import { api } from "../api.js";
import { openAddWidgetDialog } from "../components/modals.js";
import { showToast } from "../components/toast.js";
import { renderWidgetsGrid } from "../components/widgets.js";
import {
  bannerClass,
  copyText,
  esc,
  formatCause,
  formatContactBanner,
  formatDurationSeconds,
  formatRelative,
  formatSeverity,
  statusPillClass
} from "../format.js";
import { safeT, t } from "../i18n.js";
import { deviceClassIcon, icon } from "../icons.js";
import { refreshData, setSelectedDevice, store, syncUrlState } from "../state.js";

const WINDOWS = ["15m", "1h", "6h", "24h", "7d"];

let fleetFilter = "all";

function isAttention(d) {
  return d.contact_state === "late" || d.contact_state === "unresponsive";
}

function renderFleet(container, { onNavigate, onAddDevice }) {
  const devices = store.devices || [];
  const total = devices.length;
  const onlineCount = devices.filter((d) => d.contact_state === "online").length;
  const attentionCount = devices.filter(isAttention).length;
  const firingIncidents = (store.incidents || []).filter((i) => i.state === "firing");

  const filtered = devices.filter((d) => {
    if (fleetFilter === "online") return d.contact_state === "online";
    if (fleetFilter === "attention") return isAttention(d);
    return true;
  });

  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(t("overview.fleet_title"))}</h1>
        <p class="page-subtitle">${esc(t("overview.fleet_sub"))}</p>
      </div>
      <div class="page-actions">
        <button type="button" class="btn btn-primary" id="fleet-add-btn">
          ${icon("plus", "icon-sm")}
          <span>${esc(t("device.add"))}</span>
        </button>
      </div>
    </div>

    <div class="summary-strip">
      <button type="button" class="stat-tile ${fleetFilter === "all" ? "is-active" : ""}" data-fleet-filter="all">
        <span class="stat-tile-label">${esc(t("overview.stat_total"))}</span>
        <span class="stat-tile-value tabular">${total}</span>
      </button>
      <button type="button" class="stat-tile ${fleetFilter === "online" ? "is-active" : ""}" data-fleet-filter="online">
        <span class="stat-tile-label"><span class="status-dot online"></span>${esc(t("overview.stat_online"))}</span>
        <span class="stat-tile-value tabular">${onlineCount}</span>
      </button>
      <button type="button" class="stat-tile ${fleetFilter === "attention" ? "is-active" : ""}" data-fleet-filter="attention">
        <span class="stat-tile-label"><span class="status-dot unresponsive"></span>${esc(t("overview.stat_attention"))}</span>
        <span class="stat-tile-value tabular">${attentionCount}</span>
      </button>
      <button type="button" class="stat-tile" id="fleet-incidents-tile">
        <span class="stat-tile-label">${icon("bell", "icon-sm")}${esc(t("overview.stat_incidents"))}</span>
        <span class="stat-tile-value tabular">${store.firingBadgeCount}</span>
      </button>
    </div>

    ${total === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("server", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("overview.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("overview.empty_desc"))}</p>
        <button type="button" class="btn btn-primary" id="empty-enroll-btn" style="margin-top:6px">
          ${icon("plus", "icon-sm")}
          <span>${esc(t("overview.enroll_cta"))}</span>
        </button>
      </div>
    ` : `
      <div>
        <div class="section-header">
          <h2 class="section-title">${esc(t("overview.devices_heading"))}</h2>
          <span class="section-subtitle tabular">${filtered.length} / ${total}</span>
        </div>
        <div class="adw-group">
          ${filtered.map((d) => `
            <button type="button" class="adw-row adw-row-interactive" data-select-device="${esc(d.id)}">
              <div class="adw-row-main">
                <div class="adw-row-title">
                  <span class="status-dot ${esc(d.contact_state)}"></span>
                  <span translate="no">${esc(d.name)}</span>
                  <span class="pill">${icon(deviceClassIcon(d.device_class), "icon-sm")}<span>${esc(safeT(`device.class.${d.device_class}`, d.device_class))}</span></span>
                  ${d.maintenance_active ? `<span class="pill pill-paused">${esc(t("overview.maintenance"))}</span>` : ""}
                  ${d.flapping ? `<span class="pill pill-warning">${esc(t("overview.flapping"))}</span>` : ""}
                </div>
                <div class="adw-row-desc">${esc(formatContactBanner(d))}</div>
              </div>
              <div class="adw-row-end">
                <span class="pill tabular">${esc(t("overview.interval_badge", { sec: d.expected_interval_seconds }))}</span>
                <span class="pill ${statusPillClass(d.contact_state)}">${esc(safeT(`state.${d.contact_state}`, d.contact_state))}</span>
              </div>
            </button>
          `).join("")}
        </div>
      </div>
    `}

    ${firingIncidents.length > 0 ? `
      <div>
        <div class="section-header">
          <h2 class="section-title">${esc(t("overview.firing_heading"))}</h2>
          <button type="button" class="btn btn-ghost btn-sm" id="fleet-open-inbox">${esc(t("overview.view_all_incidents"))}</button>
        </div>
        <div class="adw-group">
          ${firingIncidents.slice(0, 5).map((inc) => {
            const dev = devices.find((x) => x.id === inc.device_id);
            return `
              <div class="adw-row">
                <div class="adw-row-main">
                  <div class="adw-row-title">
                    <span class="pill pill-${esc(inc.severity)}">${esc(formatSeverity(inc.severity))}</span>
                    <span>${esc(inc.rule_name)}</span>
                    ${dev ? `<span class="section-subtitle">${esc(dev.name)}</span>` : ""}
                  </div>
                  <div class="adw-row-desc">${esc(t("incidents.since", { time: formatRelative(inc.firing_since || inc.first_seen_at) }))}</div>
                </div>
                <div class="adw-row-end">
                  ${inc.acked_at ? `<span class="pill">${esc(t("incidents.acked"))}</span>` : ""}
                </div>
              </div>
            `;
          }).join("")}
        </div>
      </div>
    ` : ""}
  `;

  container.querySelector("#fleet-add-btn")?.addEventListener("click", onAddDevice);
  container.querySelector("#empty-enroll-btn")?.addEventListener("click", onAddDevice);
  container.querySelector("#fleet-incidents-tile")?.addEventListener("click", () => onNavigate("incidents"));
  container.querySelector("#fleet-open-inbox")?.addEventListener("click", () => onNavigate("incidents"));

  container.querySelectorAll("[data-fleet-filter]").forEach((btn) => {
    btn.addEventListener("click", () => {
      fleetFilter = btn.dataset.fleetFilter;
      renderFleet(container, { onNavigate, onAddDevice });
    });
  });

  container.querySelectorAll("[data-select-device]").forEach((row) => {
    row.addEventListener("click", () => {
      setSelectedDevice(row.dataset.selectDevice);
      refreshData(true);
    });
  });
}

function renderDeviceDetail(container, { onNavigate }) {
  if (store.selectedDeviceId && !store.deviceDetail) {
    container.innerHTML = `<div class="panel panel-pad"><div class="skeleton" style="height:80px"></div></div>`;
    return;
  }
  const dev = store.deviceDetail || store.devices.find((d) => d.id === store.selectedDeviceId);
  if (!dev) {
    container.innerHTML = `<div class="panel panel-pad"><div class="skeleton" style="height:80px"></div></div>`;
    return;
  }

  const rep = dev.latest_report;
  const reports = store.reports || [];
  const win = store.reportsWindow || "15m";
  const isAdmin = store.user && store.user.scope !== "viewer";
  const editing = Boolean(isAdmin && store.editingWidgets);
  const widgetsData = store.deviceWidgets || { layout: [], customized: false, catalog: [] };
  const activeIds = new Set((widgetsData.layout || []).map((w) => w.id));
  const unaddedCount = (widgetsData.catalog || []).filter((c) => !activeIds.has(c.id)).length;
  const recentEvents = [...(store.timeline || [])].reverse().slice(0, 5);
  const showCausePill = dev.cause && dev.cause !== "unknown";

  container.innerHTML = `
    <div class="page-head">
      <div>
        <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
          <span class="status-dot ${esc(dev.contact_state)}"></span>
          <h1 class="page-title" translate="no">${esc(dev.name)}</h1>
          <span class="pill">${icon(deviceClassIcon(dev.device_class), "icon-sm")}<span>${esc(safeT(`device.class.${dev.device_class}`, dev.device_class))}</span></span>
          ${dev.maintenance_active ? `<span class="pill pill-paused">${esc(t("overview.maintenance"))}</span>` : ""}
          ${dev.flapping ? `<span class="pill pill-warning">${esc(t("overview.flapping"))}</span>` : ""}
        </div>
        <p class="page-subtitle">${esc(t("overview.device_sub"))}</p>
      </div>
      <div class="page-actions">
        <div class="segmented" role="group" aria-label="${esc(t("metrics.range_label"))}">
          ${WINDOWS.map((w) => `
            <button type="button" class="segmented-btn ${win === w ? "is-active" : ""}" data-win="${w}">${w}</button>
          `).join("")}
        </div>
        <button type="button" class="btn btn-secondary btn-sm" id="copy-fp-btn" title="${esc(dev.fingerprint)}">
          ${icon("copy", "icon-sm")}
          <span class="mono">${esc(dev.fingerprint.slice(0, 12))}…</span>
        </button>
        ${isAdmin ? `
          <button type="button" class="btn ${editing ? "btn-primary" : "btn-secondary"} btn-sm" id="toggle-widgets-edit-btn">
            ${icon("sliders", "icon-sm")}
            <span>${esc(editing ? t("widgets.done") : t("widgets.customize"))}</span>
          </button>
        ` : ""}
      </div>
    </div>

    <div class="banner ${bannerClass(dev.contact_state)}">
      <div>
        <div style="font-weight:600;font-size:14px">${esc(formatContactBanner(dev))}</div>
        <div class="section-subtitle" style="margin-top:4px">
          ${esc(t("overview.thresholds", {
            late: formatDurationSeconds(dev.thresholds?.late_after_seconds),
            unresp: formatDurationSeconds(dev.thresholds?.unresponsive_after_seconds),
            alert: formatDurationSeconds(dev.thresholds?.alert_after_seconds)
          }))}
        </div>
      </div>
      <div class="adw-row-end">
        ${showCausePill ? `<span class="pill">${esc(formatCause(dev.cause, dev.cause_confidence))}</span>` : ""}
        <span class="pill ${statusPillClass(dev.contact_state)}">${esc(safeT(`state.${dev.contact_state}`, dev.contact_state))}</span>
      </div>
    </div>

    ${editing ? `
      <div class="panel panel-pad widget-edit-bar">
        <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
          <span style="font-weight:600;font-size:13.5px">${esc(t("widgets.editing_hint"))}</span>
          ${widgetsData.customized ? `<span class="pill">${esc(t("widgets.customized_badge"))}</span>` : ""}
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-primary btn-sm" id="add-widget-btn">
            ${icon("plus", "icon-sm")}
            <span>${esc(t("widgets.add"))}${unaddedCount > 0 ? ` (${unaddedCount})` : ""}</span>
          </button>
          <button type="button" class="btn btn-secondary btn-sm" id="reset-widgets-btn" ${widgetsData.customized ? "" : "disabled"}>
            <span>${esc(t("widgets.reset"))}</span>
          </button>
          <button type="button" class="btn btn-ghost btn-sm" id="done-widgets-btn">
            <span>${esc(t("widgets.done"))}</span>
          </button>
        </div>
      </div>
    ` : ""}

    <div>
      <div class="section-header">
        <h2 class="section-title">${esc(t("widgets.section_title"))}</h2>
        ${rep ? `<span class="section-subtitle tabular">${esc(t("overview.last_seen", { ago: formatRelative(rep.ingested_at) }))}</span>` : ""}
      </div>
      ${!rep ? `
        <div class="panel empty-state" style="margin-bottom:12px">
          <div class="empty-icon">${icon("activity", "icon-lg")}</div>
          <h2 class="empty-title">${esc(t("state.unknown_never_seen"))}</h2>
          <p class="empty-desc">${esc(t("overview.awaiting_report"))}</p>
        </div>
      ` : ""}
      <div id="device-widgets-host"></div>
    </div>

    <div>
      <div class="section-header">
        <h2 class="section-title">${esc(t("overview.recent_timeline"))}</h2>
        <button type="button" class="btn btn-ghost btn-sm" id="goto-timeline-btn">${esc(t("overview.view_timeline"))}</button>
      </div>
      ${recentEvents.length === 0 ? `
        <div class="panel panel-pad"><span class="section-subtitle">${esc(t("timeline.empty_title"))}</span></div>
      ` : `
        <div class="adw-group">
          ${recentEvents.map((ev) => `
            <div class="timeline-item">
              <span class="timeline-icon">${icon("clock", "icon-sm")}</span>
              <div class="timeline-body">
                <div class="timeline-head">
                  <span class="timeline-title">${esc(safeT(`timeline.ev.${ev.type}`, ev.type))}</span>
                  <span class="timeline-time tabular">${esc(formatRelative(ev.at))}</span>
                </div>
                ${ev.cause ? `<div class="timeline-meta"><span class="pill">${esc(formatCause(ev.cause, ev.confidence))}</span></div>` : ""}
              </div>
            </div>
          `).join("")}
        </div>
      `}
    </div>
  `;

  const saveLayout = async (nextLayout) => {
    try {
      const updated = await api.saveDeviceWidgets(dev.id, nextLayout);
      store.deviceWidgets = updated;
      renderDeviceDetail(container, { onNavigate });
    } catch (err) {
      showToast(err.message || t("common.unknown_error"), "error");
    }
  };

  container.querySelectorAll("[data-win]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.reportsWindow = btn.dataset.win;
      syncUrlState();
      refreshData(true);
    });
  });

  container.querySelector("#copy-fp-btn")?.addEventListener("click", async () => {
    if (await copyText(dev.fingerprint)) showToast(t("overview.copied"), "success");
    else showToast(t("common.copy_failed"));
  });

  container.querySelector("#toggle-widgets-edit-btn")?.addEventListener("click", () => {
    store.editingWidgets = !store.editingWidgets;
    renderDeviceDetail(container, { onNavigate });
  });
  container.querySelector("#done-widgets-btn")?.addEventListener("click", () => {
    store.editingWidgets = false;
    renderDeviceDetail(container, { onNavigate });
  });
  container.querySelector("#reset-widgets-btn")?.addEventListener("click", async () => {
    try {
      store.deviceWidgets = await api.resetDeviceWidgets(dev.id);
      showToast(t("widgets.reset_done"), "success");
      renderDeviceDetail(container, { onNavigate });
    } catch (err) {
      showToast(err.message || t("common.unknown_error"), "error");
    }
  });
  container.querySelector("#add-widget-btn")?.addEventListener("click", () => {
    openAddWidgetDialog({
      widgetsData,
      onAdd: async (catItem) => {
        const current = [...(store.deviceWidgets?.layout || [])];
        if (current.some((w) => w.id === catItem.id)) return;
        current.push({ id: catItem.id, width: catItem.default_width === 2 ? 2 : 1 });
        await saveLayout(current);
      }
    });
  });
  container.querySelector("#goto-timeline-btn")?.addEventListener("click", () => onNavigate("timeline"));

  const host = container.querySelector("#device-widgets-host");
  if (host) {
    renderWidgetsGrid(host, {
      dev,
      reports,
      widgetsData,
      editing,
      onMove: (idx, delta) => {
        const next = [...(widgetsData.layout || [])];
        const target = idx + delta;
        if (target < 0 || target >= next.length) return;
        [next[idx], next[target]] = [next[target], next[idx]];
        saveLayout(next);
      },
      onToggleWidth: (idx) => {
        const next = [...(widgetsData.layout || [])];
        if (!next[idx]) return;
        next[idx] = { ...next[idx], width: next[idx].width === 2 ? 1 : 2 };
        saveLayout(next);
      },
      onRemove: (idx) => {
        const next = [...(widgetsData.layout || [])];
        next.splice(idx, 1);
        saveLayout(next);
      }
    });
  }
}

export function render(container, ctx) {
  if (!store.selectedDeviceId) {
    renderFleet(container, ctx);
  } else {
    renderDeviceDetail(container, ctx);
  }
}
