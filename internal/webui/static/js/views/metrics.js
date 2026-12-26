import { deriveNetworkRates, renderTimeSeriesChart } from "../charts.js";
import { esc, formatNumber, formatPercent, formatRate } from "../format.js";
import { safeT, t } from "../i18n.js";
import { icon } from "../icons.js";
import { refreshData, setSelectedDevice, store, syncUrlState } from "../state.js";

const WINDOWS = ["15m", "1h", "6h", "24h", "7d"];

function renderDeviceChooser(container, title, desc) {
  const devices = store.devices || [];
  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(title)}</h1>
        <p class="page-subtitle">${esc(desc)}</p>
      </div>
    </div>
    ${devices.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("activity", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("overview.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("overview.empty_desc"))}</p>
      </div>
    ` : `
      <div class="adw-group">
        ${devices.map((d) => `
          <button type="button" class="adw-row adw-row-interactive" data-pick-device="${esc(d.id)}">
            <div class="adw-row-main">
              <div class="adw-row-title">
                <span class="status-dot ${esc(d.contact_state)}"></span>
                <span translate="no">${esc(d.name)}</span>
              </div>
              <div class="adw-row-desc">${esc(safeT(`state.${d.contact_state}`, d.contact_state))}</div>
            </div>
          </button>
        `).join("")}
      </div>
    `}
  `;
  container.querySelectorAll("[data-pick-device]").forEach((row) => {
    row.addEventListener("click", () => {
      setSelectedDevice(row.dataset.pickDevice);
      refreshData(true);
    });
  });
}

export function render(container) {
  const dev = store.devices.find((d) => d.id === store.selectedDeviceId) ||
    (store.deviceDetail?.id === store.selectedDeviceId ? store.deviceDetail : null);
  if (!dev) {
    renderDeviceChooser(container, t("metrics.pick_device"), t("metrics.pick_device_desc"));
    return;
  }

  const reports = store.reports || [];
  const win = store.reportsWindow;

  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(t("metrics.title"))} · ${esc(dev.name)}</h1>
        <p class="page-subtitle">${esc(t("metrics.sub"))}</p>
      </div>
      <div class="page-actions">
        <div class="segmented" role="group" aria-label="${esc(t("metrics.range_label"))}">
          ${WINDOWS.map((w) => `
            <button type="button" class="segmented-btn ${win === w ? "is-active" : ""}" data-win="${w}">${w}</button>
          `).join("")}
        </div>
      </div>
    </div>

    ${reports.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("activity", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("metrics.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("metrics.empty_desc"))}</p>
      </div>
    ` : `
      <div class="charts-grid">
        <div id="m-chart-cpu"></div>
        <div id="m-chart-mem"></div>
        <div id="m-chart-disk"></div>
        <div id="m-chart-net"></div>
        <div id="m-chart-load"></div>
        <div id="m-chart-bat"></div>
      </div>
      <p class="section-subtitle tabular">${esc(t("metrics.samples", { count: reports.length >= 2000 ? `${reports.length}+` : reports.length }))}</p>
    `}
  `;

  container.querySelectorAll("[data-win]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.reportsWindow = btn.dataset.win;
      syncUrlState();
      refreshData(true);
    });
  });

  if (reports.length === 0) return;

  const accent = getComputedStyle(document.documentElement).getPropertyValue("--accent").trim() || "#4b6fa5";
  const secondary = getComputedStyle(document.documentElement).getPropertyValue("--chart-secondary").trim() || "#5e8475";

  const pct = formatPercent;

  // Reports exist but a core metric is absent in every sample: say
  // "Not reported" instead of the generic no-samples empty chart.
  const notReported = (points) => (points.length ? undefined : t("overview.not_reported"));

  const cpuPoints = reports.filter((r) => typeof r.cpu_percent === "number").map((r) => ({ at: r.ingested_at, value: r.cpu_percent }));
  renderTimeSeriesChart(container.querySelector("#m-chart-cpu"), {
    title: t("overview.cpu"),
    yMin: 0,
    yMax: 100,
    formatValue: pct,
    emptyText: notReported(cpuPoints),
    series: [{
      name: t("overview.cpu"),
      color: accent,
      points: cpuPoints
    }]
  });

  const memPoints = reports.filter((r) => typeof r.memory_percent === "number").map((r) => ({ at: r.ingested_at, value: r.memory_percent }));
  renderTimeSeriesChart(container.querySelector("#m-chart-mem"), {
    title: t("overview.memory"),
    yMin: 0,
    yMax: 100,
    formatValue: pct,
    emptyText: notReported(memPoints),
    series: [{
      name: t("overview.memory"),
      color: accent,
      points: memPoints
    }]
  });

  const diskPoints = reports.filter((r) => typeof r.disk_percent === "number").map((r) => ({ at: r.ingested_at, value: r.disk_percent }));
  renderTimeSeriesChart(container.querySelector("#m-chart-disk"), {
    title: t("overview.disk"),
    yMin: 0,
    yMax: 100,
    formatValue: pct,
    emptyText: notReported(diskPoints),
    series: [{
      name: t("overview.disk"),
      color: accent,
      points: diskPoints
    }]
  });

  const net = deriveNetworkRates(reports);
  renderTimeSeriesChart(container.querySelector("#m-chart-net"), {
    title: t("overview.network"),
    yMin: 0,
    formatValue: formatRate,
    emptyText: notReported([...net.rxPoints, ...net.txPoints]),
    series: [
      { name: t("metrics.rx"), color: accent, points: net.rxPoints },
      { name: t("metrics.tx"), color: secondary, points: net.txPoints }
    ]
  });

  const loadPoints = reports.filter((r) => typeof r.load_avg_1 === "number").map((r) => ({ at: r.ingested_at, value: r.load_avg_1 }));
  const loadHost = container.querySelector("#m-chart-load");
  if (loadPoints.length > 0 && loadHost) {
    renderTimeSeriesChart(loadHost, {
      title: t("overview.load"),
      yMin: 0,
      formatValue: (v) => formatNumber(v, 2),
      series: [{ name: t("overview.load"), color: accent, points: loadPoints }]
    });
  } else {
    loadHost?.remove();
  }

  const batPoints = reports.filter((r) => typeof r.battery_percent === "number").map((r) => ({ at: r.ingested_at, value: r.battery_percent }));
  const batHost = container.querySelector("#m-chart-bat");
  if (batPoints.length > 0 && batHost) {
    renderTimeSeriesChart(batHost, {
      title: t("overview.battery"),
      yMin: 0,
      yMax: 100,
      formatValue: pct,
      series: [{ name: t("overview.battery"), color: accent, points: batPoints }]
    });
  } else {
    batHost?.remove();
  }
}
