import { deriveNetworkRates, renderTimeSeriesChart } from "../charts.js";
import { showToast } from "../components/toast.js";
import {
  bannerClass,
  copyText,
  esc,
  formatBytes,
  formatCause,
  formatContactBanner,
  formatDurationSeconds,
  formatNumber,
  formatPercent,
  formatRate,
  formatRelative,
  formatSeverity,
  statusPillClass
} from "../format.js";
import { safeT, t } from "../i18n.js";
import { deviceClassIcon, icon } from "../icons.js";
import { refreshData, setSelectedDevice, store } from "../state.js";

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
  // While the first detail fetch for a newly selected device is in
  // flight, show a skeleton: the fleet entry carries no latest_report
  // and would falsely render the "awaiting first report" empty state.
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
  const sameBootTip = reports.length >= 2 &&
    reports[reports.length - 1].boot_id === reports[reports.length - 2].boot_id;
  const tipAt = reports.length
    ? (reports[reports.length - 1].collected_at || reports[reports.length - 1].ingested_at)
    : "";
  const rates = deriveNetworkRates(reports);
  const lastRx = rates.rxPoints[rates.rxPoints.length - 1];
  const lastTx = rates.txPoints[rates.txPoints.length - 1];
  const lastRxRate = sameBootTip && lastRx && lastRx.at === tipAt ? lastRx.value : null;
  const lastTxRate = sameBootTip && lastTx && lastTx.at === tipAt ? lastTx.value : null;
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
        <button type="button" class="btn btn-secondary btn-sm" id="copy-fp-btn" title="${esc(dev.fingerprint)}">
          ${icon("copy", "icon-sm")}
          <span class="mono">${esc(dev.fingerprint.slice(0, 12))}…</span>
        </button>
        <button type="button" class="btn btn-secondary btn-sm" id="goto-metrics-btn">
          ${icon("activity", "icon-sm")}
          <span>${esc(t("overview.view_metrics"))}</span>
        </button>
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

    ${rep ? `
      <div>
        <div class="section-header">
          <h2 class="section-title">${esc(t("overview.metrics_heading"))}</h2>
          <span class="section-subtitle tabular">${esc(t("overview.last_seen", { ago: formatRelative(rep.ingested_at) }))}</span>
        </div>
        <div class="metric-grid">
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.cpu"))}</span>
            <span class="metric-value tabular">${esc(formatPercent(rep.cpu_percent))}</span>
            <span class="metric-sub tabular">${String(dev.device_class || "").startsWith("android_") && rep.cpu_percent === undefined ? esc(t("overview.cpu_android_restricted")) : `${esc(t("overview.load"))}: ${esc(rep.load_avg_1 !== undefined ? formatNumber(rep.load_avg_1, 2) : t("overview.not_reported"))}`}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.memory"))}</span>
            <span class="metric-value tabular">${esc(formatPercent(rep.memory_percent))}</span>
            <span class="metric-sub tabular">${esc(t("overview.interval_badge", { sec: dev.expected_interval_seconds }))}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.disk"))}</span>
            <span class="metric-value tabular">${esc(formatPercent(rep.disk_percent))}</span>
            <span class="metric-sub tabular">${esc(rep.disk_used_bytes !== undefined && rep.disk_total_bytes !== undefined ? `${formatBytes(rep.disk_used_bytes)} / ${formatBytes(rep.disk_total_bytes)}` : t("overview.not_reported"))}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.network"))}</span>
            <span class="metric-value tabular" style="font-size:15.5px;display:flex;flex-wrap:wrap;gap:4px 10px">
              <span style="white-space:nowrap">↓ ${esc(formatRate(lastRxRate))}</span>
              <span style="white-space:nowrap">↑ ${esc(formatRate(lastTxRate))}</span>
            </span>
            <span class="metric-sub tabular">${esc(t("overview.network_total", { rx: formatBytes(rep.network_rx_bytes), tx: formatBytes(rep.network_tx_bytes) }))}</span>
          </div>
          <div class="panel metric-cell">
            <span class="metric-label">${esc(t("overview.uptime"))}</span>
            <span class="metric-value tabular">${esc(formatDurationSeconds(rep.uptime_seconds))}</span>
            <span class="metric-sub tabular">${esc(t("overview.battery"))}: ${esc(rep.battery_percent !== undefined ? formatPercent(rep.battery_percent) : t("overview.not_reported"))}</span>
          </div>
        </div>
      </div>

      <div>
        <div class="section-header">
          <h2 class="section-title">${esc(t("overview.recent_charts"))}</h2>
        </div>
        <div class="charts-grid">
          <div id="ov-chart-cpu"></div>
          <div id="ov-chart-mem"></div>
        </div>
      </div>
    ` : `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("activity", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("state.unknown_never_seen"))}</h2>
        <p class="empty-desc">${esc(t("overview.awaiting_report"))}</p>
      </div>
    `}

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

  container.querySelector("#copy-fp-btn")?.addEventListener("click", async () => {
    if (await copyText(dev.fingerprint)) showToast(t("overview.copied"), "success");
    else showToast(t("common.copy_failed"));
  });
  container.querySelector("#goto-metrics-btn")?.addEventListener("click", () => onNavigate("metrics"));
  container.querySelector("#goto-timeline-btn")?.addEventListener("click", () => onNavigate("timeline"));

  if (rep) {
    const accent = getComputedStyle(document.documentElement).getPropertyValue("--accent").trim() || "#4b6fa5";
    const cpuHost = container.querySelector("#ov-chart-cpu");
    const memHost = container.querySelector("#ov-chart-mem");
    if (cpuHost) {
      renderTimeSeriesChart(cpuHost, {
        title: t("overview.cpu"),
        yMin: 0,
        yMax: 100,
        formatValue: formatPercent,
        series: [{
          name: t("overview.cpu"),
          color: accent,
          points: reports.filter((r) => typeof r.cpu_percent === "number").map((r) => ({ at: r.ingested_at, value: r.cpu_percent }))
        }]
      });
    }
    if (memHost) {
      renderTimeSeriesChart(memHost, {
        title: t("overview.memory"),
        yMin: 0,
        yMax: 100,
        formatValue: formatPercent,
        series: [{
          name: t("overview.memory"),
          color: accent,
          points: reports.filter((r) => typeof r.memory_percent === "number").map((r) => ({ at: r.ingested_at, value: r.memory_percent }))
        }]
      });
    }
  }
}

export function render(container, ctx) {
  if (!store.selectedDeviceId) {
    renderFleet(container, ctx);
  } else {
    renderDeviceDetail(container, ctx);
  }
}
