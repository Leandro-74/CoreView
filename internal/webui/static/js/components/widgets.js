import { deriveNetworkRates, renderTimeSeriesChart } from "../charts.js";
import {
  esc,
  formatBytes,
  formatDurationSeconds,
  formatNumber,
  formatPercent,
  formatRate
} from "../format.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";

export function widgetTitle(id, catalogMap) {
  const cat = catalogMap?.get(id);
  if (id.startsWith("ext:")) {
    return cat?.title || cat?.extension?.widget?.title || cat?.extension?.name || id.slice(4);
  }
  switch (id) {
    case "builtin:cpu": return t("widget.cpu");
    case "builtin:gpu": return t("widget.gpu");
    case "builtin:memory": return t("widget.memory");
    case "builtin:disk": return t("widget.disk");
    case "builtin:network": return t("widget.network");
    case "builtin:battery": return t("widget.battery");
    case "builtin:load": return t("widget.load");
    case "builtin:uptime": return t("widget.uptime");
    default: return id;
  }
}

export function widgetDescription(item) {
  if (!item) return "";
  if (item.kind === "extension") return item.description || "";
  switch (item.id) {
    case "builtin:cpu": return t("widget.desc.cpu");
    case "builtin:gpu": return t("widget.desc.gpu");
    case "builtin:memory": return t("widget.desc.memory");
    case "builtin:disk": return t("widget.desc.disk");
    case "builtin:network": return t("widget.desc.network");
    case "builtin:battery": return t("widget.desc.battery");
    case "builtin:load": return t("widget.desc.load");
    case "builtin:uptime": return t("widget.desc.uptime");
    default: return "";
  }
}

function accentColor() {
  return getComputedStyle(document.documentElement).getPropertyValue("--accent").trim() || "#4b6fa5";
}

function secondaryColor() {
  return getComputedStyle(document.documentElement).getPropertyValue("--chart-secondary").trim() || "#5e8475";
}

function formatMetricValue(val, unit, decimals = 1) {
  if (val === null || val === undefined || (typeof val === "number" && Number.isNaN(val))) {
    return t("overview.not_reported");
  }
  if (typeof val === "string") return val;
  if (typeof val !== "number") return String(val);
  if (unit === "bytes") return formatBytes(val);
  if (unit === "B/s") return formatRate(val);
  if (unit === "%") return formatPercent(val);
  const num = formatNumber(val, decimals);
  return unit ? `${num}\u00a0${unit}` : num;
}

function renderEditHeaderControls(item, idx, total, editing) {
  if (!editing) return "";
  return `
    <div class="widget-edit-controls">
      <button type="button" class="btn btn-ghost btn-icon btn-sm" data-w-move="${idx}:-1" ${idx === 0 ? "disabled" : ""} title="${esc(t("widgets.move_up"))}" aria-label="${esc(t("widgets.move_up"))}">${icon("arrowUp", "icon-sm")}</button>
      <button type="button" class="btn btn-ghost btn-icon btn-sm" data-w-move="${idx}:1" ${idx === total - 1 ? "disabled" : ""} title="${esc(t("widgets.move_down"))}" aria-label="${esc(t("widgets.move_down"))}">${icon("arrowDown", "icon-sm")}</button>
      <button type="button" class="btn btn-secondary btn-sm tabular" data-w-width="${idx}" title="${esc(t("widgets.toggle_width"))}">${item.width === 2 ? "2x" : "1x"}</button>
      <button type="button" class="btn btn-ghost btn-icon btn-sm" data-w-remove="${idx}" title="${esc(t("widgets.remove"))}" aria-label="${esc(t("widgets.remove"))}">${icon("x", "icon-sm")}</button>
    </div>
  `;
}

function renderCPUWidget(card, { dev, rep, reports, accent }) {
  const isAndroidRestricted = String(dev.device_class || "").startsWith("android_") && rep?.cpu_percent === undefined;
  const cores = Array.isArray(rep?.cpu_per_core_percent) ? rep.cpu_per_core_percent : [];

  const pills = [];
  if (typeof rep?.cpu_temp_c === "number") pills.push(`${t("widget.temp")}: ${formatNumber(rep.cpu_temp_c, 1)}\u00a0°C`);
  if (typeof rep?.cpu_power_w === "number") pills.push(`${t("widget.power")}: ${formatNumber(rep.cpu_power_w, 1)}\u00a0W`);
  if (typeof rep?.cpu_freq_mhz === "number") pills.push(`${t("widget.freq")}: ${formatNumber(rep.cpu_freq_mhz, 0)}\u00a0MHz`);
  if (typeof rep?.load_avg_1 === "number") pills.push(`${t("overview.load")}: ${formatNumber(rep.load_avg_1, 2)}`);

  const body = card.querySelector(".widget-body");
  body.innerHTML = `
    <div class="widget-kpi-row">
      <div class="widget-kpi tabular">${esc(isAndroidRestricted ? t("overview.cpu_android_restricted") : formatPercent(rep?.cpu_percent))}</div>
      ${pills.length ? `
        <div class="widget-pills">
          ${pills.map((p) => `<span class="pill tabular">${esc(p)}</span>`).join("")}
        </div>
      ` : ""}
    </div>
    ${cores.length > 0 ? `
      <div class="widget-subblock">
        <div class="widget-sublabel">${esc(t("widget.per_core", { count: cores.length }))}</div>
        <div class="core-grid">
          ${cores.map((pct, i) => {
            const clamped = Math.max(0, Math.min(100, Number(pct) || 0));
            return `
              <div class="core-cell" title="C${i}: ${esc(formatPercent(clamped))}">
                <div class="core-meta tabular">
                  <span>C${i}</span>
                  <span>${esc(formatNumber(clamped, 0))}%</span>
                </div>
                <div class="progress-track">
                  <div class="progress-fill" style="width:${clamped.toFixed(1)}%"></div>
                </div>
              </div>
            `;
          }).join("")}
        </div>
      </div>
    ` : ""}
    <div class="widget-chart-host"></div>
  `;

  const points = (reports || [])
    .filter((r) => typeof r.cpu_percent === "number")
    .map((r) => ({ at: r.ingested_at, value: r.cpu_percent }));
  renderTimeSeriesChart(body.querySelector(".widget-chart-host"), {
    title: t("overview.cpu"),
    yMin: 0,
    yMax: 100,
    formatValue: formatPercent,
    emptyText: isAndroidRestricted ? t("overview.cpu_android_restricted") : t("overview.not_reported"),
    series: [{ name: t("overview.cpu"), color: accent, points }]
  });
}

function renderGPUWidget(card, { rep, reports, accent, secondary }) {
  const gpus = Array.isArray(rep?.gpus) ? rep.gpus : [];
  const body = card.querySelector(".widget-body");
  if (gpus.length === 0) {
    body.innerHTML = `<div class="widget-empty">${esc(t("widget.gpu_none"))}</div>`;
    return;
  }

  body.innerHTML = `
    <div class="gpu-list">
      ${gpus.map((g, pos) => {
        const vramPct = typeof g.vram_percent === "number"
          ? Math.max(0, Math.min(100, g.vram_percent))
          : (typeof g.vram_used_bytes === "number" && typeof g.vram_total_bytes === "number" && g.vram_total_bytes > 0
            ? Math.max(0, Math.min(100, (g.vram_used_bytes / g.vram_total_bytes) * 100))
            : null);
        const pills = [];
        if (typeof g.temp_c === "number") pills.push(`${t("widget.temp")}: ${formatNumber(g.temp_c, 1)}\u00a0°C`);
        if (typeof g.power_w === "number") pills.push(`${t("widget.power")}: ${formatNumber(g.power_w, 1)}\u00a0W`);
        if (typeof g.freq_mhz === "number") pills.push(`${t("widget.freq")}: ${formatNumber(g.freq_mhz, 0)}\u00a0MHz`);

        return `
          <div class="gpu-item">
            <div class="gpu-head">
              <div class="gpu-name">
                <span translate="no">${esc(g.name || `GPU ${g.index}`)}</span>
                ${g.vendor ? `<span class="pill">${esc(g.vendor.toUpperCase())}</span>` : ""}
              </div>
              <span class="widget-kpi-sm tabular">${esc(formatPercent(g.util_percent))}</span>
            </div>
            ${pills.length ? `
              <div class="widget-pills">
                ${pills.map((p) => `<span class="pill tabular">${esc(p)}</span>`).join("")}
              </div>
            ` : ""}
            ${g.vram_total_bytes !== undefined || vramPct !== null ? `
              <div class="progress-row">
                <div class="progress-label-row tabular">
                  <span>${esc(t("widget.vram"))}</span>
                  <span>${esc(g.vram_used_bytes !== undefined && g.vram_total_bytes !== undefined
                    ? `${formatBytes(g.vram_used_bytes)} / ${formatBytes(g.vram_total_bytes)} (${formatPercent(vramPct)})`
                    : formatPercent(vramPct))}</span>
                </div>
                <div class="progress-track">
                  <div class="progress-fill" style="width:${(vramPct ?? 0).toFixed(1)}%"></div>
                </div>
              </div>
            ` : ""}
            <div class="widget-chart-host" data-gpu-chart="${pos}"></div>
          </div>
        `;
      }).join("")}
    </div>
  `;

  gpus.forEach((g, pos) => {
    const host = body.querySelector(`[data-gpu-chart="${pos}"]`);
    if (!host) return;
    const utilPts = [];
    const vramPts = [];
    for (const r of reports || []) {
      const match = Array.isArray(r.gpus) ? r.gpus.find((x) => x.index === g.index) : null;
      if (!match) continue;
      if (typeof match.util_percent === "number") utilPts.push({ at: r.ingested_at, value: match.util_percent });
      if (typeof match.vram_percent === "number") vramPts.push({ at: r.ingested_at, value: match.vram_percent });
    }
    if (utilPts.length === 0 && vramPts.length === 0) {
      host.remove();
      return;
    }
    const series = [];
    if (utilPts.length > 0) series.push({ name: t("widget.gpu_util"), color: accent, points: utilPts });
    if (vramPts.length > 0) series.push({ name: t("widget.vram"), color: secondary, points: vramPts });
    renderTimeSeriesChart(host, {
      title: g.name || `GPU ${g.index}`,
      yMin: 0,
      yMax: 100,
      formatValue: formatPercent,
      series
    });
  });
}

function renderSimpleChartWidget(card, { title, valueText, subText, progressPct, yMin, yMax, formatValue, series, emptyText }) {
  const body = card.querySelector(".widget-body");
  body.innerHTML = `
    <div class="widget-kpi-row">
      <div class="widget-kpi tabular">${esc(valueText)}</div>
      ${subText ? `<span class="section-subtitle tabular">${esc(subText)}</span>` : ""}
    </div>
    ${progressPct !== null && progressPct !== undefined ? `
      <div class="progress-track">
        <div class="progress-fill" style="width:${Math.max(0, Math.min(100, progressPct)).toFixed(1)}%"></div>
      </div>
    ` : ""}
    <div class="widget-chart-host"></div>
  `;
  const host = body.querySelector(".widget-chart-host");
  if (series && series.length > 0) {
    renderTimeSeriesChart(host, { title, yMin, yMax, formatValue, emptyText, series });
  } else {
    host.remove();
  }
}

function renderExtensionWidget(card, { extId, catItem, rep, reports, accent, secondary }) {
  const body = card.querySelector(".widget-body");
  const manifest = catItem?.extension;
  if (!manifest) {
    body.innerHTML = `<div class="widget-empty">${esc(t("widget.ext_unavailable"))}</div>`;
    return;
  }

  const metricMap = new Map((manifest.metrics || []).map((m) => [m.key, m]));
  const sample = rep?.extensions?.[extId];
  const values = sample?.values || {};
  const blocks = manifest.widget?.blocks || [];

  const blocksHtml = blocks.map((blk, bIdx) => {
    switch (blk.type) {
      case "stat": {
        const m = metricMap.get(blk.metric);
        const raw = values[blk.metric];
        const unit = blk.unit || m?.unit || "";
        return `
          <div class="ext-block ext-stat">
            <div class="widget-sublabel">${esc(blk.title || m?.label || blk.metric)}</div>
            <div class="widget-kpi tabular">${esc(formatMetricValue(raw, unit))}</div>
          </div>
        `;
      }
      case "progress": {
        const m = metricMap.get(blk.metric);
        const raw = Number(values[blk.metric]);
        const unit = blk.unit || m?.unit || "";
        let maxVal = typeof m?.max === "number" ? m.max : 100;
        if (blk.max_metric && typeof values[blk.max_metric] === "number" && values[blk.max_metric] > 0) {
          maxVal = values[blk.max_metric];
        }
        const pct = Number.isFinite(raw) && maxVal > 0 ? Math.max(0, Math.min(100, (raw / maxVal) * 100)) : 0;
        const valStr = Number.isFinite(raw)
          ? (blk.max_metric ? `${formatMetricValue(raw, unit)} / ${formatMetricValue(maxVal, unit)}` : formatMetricValue(raw, unit))
          : t("overview.not_reported");
        return `
          <div class="ext-block progress-row">
            <div class="progress-label-row tabular">
              <span>${esc(blk.title || m?.label || blk.metric)}</span>
              <span>${esc(valStr)}</span>
            </div>
            <div class="progress-track">
              <div class="progress-fill" style="width:${pct.toFixed(1)}%"></div>
            </div>
          </div>
        `;
      }
      case "bar_grid": {
        const keys = blk.metrics || [];
        return `
          <div class="ext-block widget-subblock">
            ${blk.title ? `<div class="widget-sublabel">${esc(blk.title)}</div>` : ""}
            <div class="core-grid">
              ${keys.map((k) => {
                const m = metricMap.get(k);
                const raw = Number(values[k]);
                const maxVal = typeof m?.max === "number" && m.max > 0 ? m.max : 100;
                const pct = Number.isFinite(raw) ? Math.max(0, Math.min(100, (raw / maxVal) * 100)) : 0;
                return `
                  <div class="core-cell">
                    <div class="core-meta tabular">
                      <span>${esc(m?.label || k)}</span>
                      <span>${esc(formatMetricValue(Number.isFinite(raw) ? raw : null, blk.unit || m?.unit || ""))}</span>
                    </div>
                    <div class="progress-track">
                      <div class="progress-fill" style="width:${pct.toFixed(1)}%"></div>
                    </div>
                  </div>
                `;
              }).join("")}
            </div>
          </div>
        `;
      }
      case "key_value": {
        const keys = blk.metrics || [];
        return `
          <div class="ext-block widget-subblock">
            ${blk.title ? `<div class="widget-sublabel">${esc(blk.title)}</div>` : ""}
            <div class="kv-list">
              ${keys.map((k) => {
                const m = metricMap.get(k);
                return `
                  <div class="kv-row">
                    <span class="kv-key">${esc(m?.label || k)}</span>
                    <span class="kv-val tabular">${esc(formatMetricValue(values[k], m?.unit || ""))}</span>
                  </div>
                `;
              }).join("")}
            </div>
          </div>
        `;
      }
      case "timeseries":
        return `<div class="ext-block widget-chart-host" data-ext-chart="${bIdx}"></div>`;
      default:
        return "";
    }
  }).join("");

  body.innerHTML = `
    ${sample?.error ? `<div class="pill pill-warning" style="align-self:flex-start">${esc(sample.error)}</div>` : ""}
    ${blocksHtml}
  `;

  blocks.forEach((blk, bIdx) => {
    if (blk.type !== "timeseries") return;
    const host = body.querySelector(`[data-ext-chart="${bIdx}"]`);
    if (!host) return;
    const palette = [accent, secondary, "#b57c3b", "#7a66a8"];
    const series = (blk.metrics || []).map((k, sIdx) => {
      const m = metricMap.get(k);
      const pts = [];
      for (const r of reports || []) {
        const v = r.extensions?.[extId]?.values?.[k];
        if (typeof v === "number") pts.push({ at: r.ingested_at, value: v });
      }
      return { name: m?.label || k, color: palette[sIdx % palette.length], points: pts };
    });
    const firstMetric = metricMap.get((blk.metrics || [])[0]);
    const unit = blk.unit || firstMetric?.unit || "";
    renderTimeSeriesChart(host, {
      title: blk.title || manifest.widget?.title || manifest.name,
      formatValue: (v) => formatMetricValue(v, unit),
      emptyText: t("overview.not_reported"),
      series
    });
  });
}

export function renderWidgetsGrid(container, {
  dev,
  reports,
  widgetsData,
  editing = false,
  onMove,
  onToggleWidth,
  onRemove
}) {
  const layout = widgetsData?.layout || [];
  if (layout.length === 0) {
    container.innerHTML = `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("dashboard", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("widgets.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("widgets.empty_desc"))}</p>
      </div>
    `;
    return;
  }

  const catalogMap = new Map((widgetsData?.catalog || []).map((c) => [c.id, c]));
  const rep = dev?.latest_report || (reports && reports.length ? reports[reports.length - 1] : null);
  const accent = accentColor();
  const secondary = secondaryColor();

  container.innerHTML = `
    <div class="widgets-grid">
      ${layout.map((item, idx) => {
        const cat = catalogMap.get(item.id);
        const title = widgetTitle(item.id, catalogMap);
        const extVer = item.id.startsWith("ext:") && cat?.extension?.version ? `v${cat.extension.version}` : "";
        return `
          <section class="panel widget-card ${item.width === 2 ? "widget-span-2" : ""} ${editing ? "is-editing" : ""}" data-widget-idx="${idx}">
            <div class="widget-head">
              <div class="widget-title-wrap">
                <h3 class="widget-title" translate="no">${esc(title)}</h3>
                ${extVer ? `<span class="pill tabular">${esc(extVer)}</span>` : ""}
              </div>
              ${renderEditHeaderControls(item, idx, layout.length, editing)}
            </div>
            <div class="widget-body"></div>
          </section>
        `;
      }).join("")}
    </div>
  `;

  const net = deriveNetworkRates(reports || []);
  const sameBootTip = (reports || []).length >= 2 &&
    reports[reports.length - 1].boot_id === reports[reports.length - 2].boot_id;
  const tipAt = reports && reports.length
    ? (reports[reports.length - 1].collected_at || reports[reports.length - 1].ingested_at)
    : "";
  const lastRx = net.rxPoints[net.rxPoints.length - 1];
  const lastTx = net.txPoints[net.txPoints.length - 1];
  const lastRxRate = sameBootTip && lastRx && lastRx.at === tipAt ? lastRx.value : null;
  const lastTxRate = sameBootTip && lastTx && lastTx.at === tipAt ? lastTx.value : null;

  layout.forEach((item, idx) => {
    const card = container.querySelector(`[data-widget-idx="${idx}"]`);
    if (!card) return;

    if (item.id === "builtin:cpu") {
      renderCPUWidget(card, { dev, rep, reports, accent });
    } else if (item.id === "builtin:gpu") {
      renderGPUWidget(card, { rep, reports, accent, secondary });
    } else if (item.id === "builtin:memory") {
      const pts = (reports || []).filter((r) => typeof r.memory_percent === "number").map((r) => ({ at: r.ingested_at, value: r.memory_percent }));
      renderSimpleChartWidget(card, {
        title: t("overview.memory"),
        valueText: formatPercent(rep?.memory_percent),
        progressPct: rep?.memory_percent,
        yMin: 0,
        yMax: 100,
        formatValue: formatPercent,
        emptyText: t("overview.not_reported"),
        series: [{ name: t("overview.memory"), color: accent, points: pts }]
      });
    } else if (item.id === "builtin:disk") {
      const pts = (reports || []).filter((r) => typeof r.disk_percent === "number").map((r) => ({ at: r.ingested_at, value: r.disk_percent }));
      const sub = rep?.disk_used_bytes !== undefined && rep?.disk_total_bytes !== undefined
        ? `${formatBytes(rep.disk_used_bytes)} / ${formatBytes(rep.disk_total_bytes)}`
        : "";
      renderSimpleChartWidget(card, {
        title: t("overview.disk"),
        valueText: formatPercent(rep?.disk_percent),
        subText: sub,
        progressPct: rep?.disk_percent,
        yMin: 0,
        yMax: 100,
        formatValue: formatPercent,
        emptyText: t("overview.not_reported"),
        series: [{ name: t("overview.disk"), color: accent, points: pts }]
      });
    } else if (item.id === "builtin:network") {
      renderSimpleChartWidget(card, {
        title: t("overview.network"),
        valueText: `↓ ${formatRate(lastRxRate)}  ↑ ${formatRate(lastTxRate)}`,
        subText: rep ? t("overview.network_total", { rx: formatBytes(rep.network_rx_bytes), tx: formatBytes(rep.network_tx_bytes) }) : "",
        yMin: 0,
        formatValue: formatRate,
        emptyText: t("overview.not_reported"),
        series: [
          { name: t("metrics.rx"), color: accent, points: net.rxPoints },
          { name: t("metrics.tx"), color: secondary, points: net.txPoints }
        ]
      });
    } else if (item.id === "builtin:battery") {
      const pts = (reports || []).filter((r) => typeof r.battery_percent === "number").map((r) => ({ at: r.ingested_at, value: r.battery_percent }));
      renderSimpleChartWidget(card, {
        title: t("overview.battery"),
        valueText: formatPercent(rep?.battery_percent),
        progressPct: rep?.battery_percent,
        yMin: 0,
        yMax: 100,
        formatValue: formatPercent,
        emptyText: t("overview.not_reported"),
        series: [{ name: t("overview.battery"), color: accent, points: pts }]
      });
    } else if (item.id === "builtin:load") {
      const pts = (reports || []).filter((r) => typeof r.load_avg_1 === "number").map((r) => ({ at: r.ingested_at, value: r.load_avg_1 }));
      renderSimpleChartWidget(card, {
        title: t("overview.load"),
        valueText: rep?.load_avg_1 !== undefined ? formatNumber(rep.load_avg_1, 2) : t("overview.not_reported"),
        yMin: 0,
        formatValue: (v) => formatNumber(v, 2),
        emptyText: t("overview.not_reported"),
        series: [{ name: t("overview.load"), color: accent, points: pts }]
      });
    } else if (item.id === "builtin:uptime") {
      renderSimpleChartWidget(card, {
        title: t("overview.uptime"),
        valueText: rep ? formatDurationSeconds(rep.uptime_seconds) : t("overview.not_reported"),
        subText: t("overview.interval_badge", { sec: dev.expected_interval_seconds })
      });
    } else if (item.id.startsWith("ext:")) {
      renderExtensionWidget(card, {
        extId: item.id.slice(4),
        catItem: catalogMap.get(item.id),
        rep,
        reports,
        accent,
        secondary
      });
    }
  });

  if (editing) {
    container.querySelectorAll("[data-w-move]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const [i, d] = btn.dataset.wMove.split(":").map(Number);
        onMove?.(i, d);
      });
    });
    container.querySelectorAll("[data-w-width]").forEach((btn) => {
      btn.addEventListener("click", () => onToggleWidth?.(Number(btn.dataset.wWidth)));
    });
    container.querySelectorAll("[data-w-remove]").forEach((btn) => {
      btn.addEventListener("click", () => onRemove?.(Number(btn.dataset.wRemove)));
    });
  }
}
