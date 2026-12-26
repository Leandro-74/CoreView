import { esc, formatClock } from "./format.js";
import { t } from "./i18n.js";

// One AbortController per mounted chart host: disposing/re-rendering
// a host aborts prior window/stage listeners so polls never leak them.
const activeCharts = new Map();

export function disposeCharts(container) {
  for (const [host, ctrl] of activeCharts) {
    if (!container || container.contains(host) || !document.contains(host)) {
      ctrl.abort();
      activeCharts.delete(host);
    }
  }
}

// Series colors are interpolated into SVG attributes and style
// strings; only allow plain CSS color values through.
function safeColor(color) {
  const c = String(color || "").trim();
  if (/^#[0-9a-fA-F]{3,8}$/.test(c)) return c;
  if (/^rgb\(\s*\d{1,3}\s*,\s*\d{1,3}\s*,\s*\d{1,3}\s*\)$/.test(c)) return c;
  if (/^var\(--[a-zA-Z0-9-]+\)$/.test(c)) return c;
  return "#888888";
}

export function deriveNetworkRates(reports) {
  const rxPoints = [];
  const txPoints = [];
  for (let i = 1; i < reports.length; i++) {
    const prev = reports[i - 1];
    const curr = reports[i];
    if (!prev || !curr || prev.boot_id !== curr.boot_id) continue;
    const prevAt = prev.collected_at || prev.ingested_at;
    const currAt = curr.collected_at || curr.ingested_at;
    const t0 = Date.parse(prevAt);
    const t1 = Date.parse(currAt);
    const dt = (t1 - t0) / 1000;
    if (!Number.isFinite(dt) || dt <= 0) continue;

    if (
      typeof prev.network_rx_bytes === "number" &&
      typeof curr.network_rx_bytes === "number" &&
      curr.network_rx_bytes >= prev.network_rx_bytes
    ) {
      rxPoints.push({ at: currAt, value: (curr.network_rx_bytes - prev.network_rx_bytes) / dt });
    }
    if (
      typeof prev.network_tx_bytes === "number" &&
      typeof curr.network_tx_bytes === "number" &&
      curr.network_tx_bytes >= prev.network_tx_bytes
    ) {
      txPoints.push({ at: currAt, value: (curr.network_tx_bytes - prev.network_tx_bytes) / dt });
    }
  }
  return { rxPoints, txPoints };
}

function summarize(points) {
  if (!points || points.length === 0) return null;
  let min = Infinity;
  let max = -Infinity;
  let sum = 0;
  for (const p of points) {
    if (p.value < min) min = p.value;
    if (p.value > max) max = p.value;
    sum += p.value;
  }
  return { min, avg: sum / points.length, max };
}

export function renderTimeSeriesChart(host, {
  title,
  series,
  formatValue,
  yMin,
  yMax,
  emptyText,
  height = 178
}) {
  activeCharts.get(host)?.abort();
  const controller = new AbortController();
  activeCharts.set(host, controller);
  const { signal } = controller;

  const validSeries = (series || []).map((s) => ({
    ...s,
    color: safeColor(s.color),
    points: (s.points || [])
      .map((p) => ({ ms: Date.parse(p.at), at: p.at, value: p.value }))
      .filter((p) => Number.isFinite(p.ms) && typeof p.value === "number" && Number.isFinite(p.value))
  }));

  const allPoints = validSeries.flatMap((s) => s.points);
  if (allPoints.length === 0) {
    host.innerHTML = `
      <div class="panel chart-card">
        <div class="chart-head">
          <span class="chart-title">${esc(title)}</span>
        </div>
        <div class="empty-state" style="padding:26px 12px">
          <span class="section-subtitle">${esc(emptyText || t("metrics.empty_title"))}</span>
        </div>
      </div>
    `;
    return;
  }

  let minMs = Infinity;
  let maxMs = -Infinity;
  let dataMin = Infinity;
  let dataMax = -Infinity;
  for (const p of allPoints) {
    if (p.ms < minMs) minMs = p.ms;
    if (p.ms > maxMs) maxMs = p.ms;
    if (p.value < dataMin) dataMin = p.value;
    if (p.value > dataMax) dataMax = p.value;
  }

  if (maxMs === minMs) {
    minMs -= 30000;
    maxMs += 30000;
  }

  let lo = yMin !== undefined ? yMin : dataMin;
  let hi = yMax !== undefined ? yMax : dataMax;
  if (hi <= lo) {
    hi = lo + (lo === 0 ? 1 : Math.abs(lo) * 0.2);
  } else if (yMax === undefined) {
    hi = lo + (hi - lo) * 1.1;
  }

  const W = 600;
  const H = height;
  const pad = { top: 10, right: 12, bottom: 26, left: 54 };
  const plotW = W - pad.left - pad.right;
  const plotH = H - pad.top - pad.bottom;

  const xOf = (ms) => pad.left + ((ms - minMs) / (maxMs - minMs)) * plotW;
  const yOf = (val) => {
    const clamped = Math.max(lo, Math.min(hi, val));
    return pad.top + plotH - ((clamped - lo) / (hi - lo)) * plotH;
  };

  const yTicks = [lo, lo + (hi - lo) * 0.5, hi];
  const gridSvg = yTicks.map((v) => {
    const y = yOf(v).toFixed(1);
    return `
      <line x1="${pad.left}" y1="${y}" x2="${W - pad.right}" y2="${y}" stroke="var(--divider)" stroke-width="1"/>
      <text x="${pad.left - 8}" y="${Number(y) + 3.5}" text-anchor="end" fill="var(--text-muted)" font-size="10.5" class="tabular">${esc(formatValue(v))}</text>
    `;
  }).join("");

  const xTickCount = 4;
  const xTicksSvg = Array.from({ length: xTickCount }, (_, i) => {
    const ms = minMs + ((maxMs - minMs) * i) / (xTickCount - 1);
    const x = xOf(ms).toFixed(1);
    const anchor = i === 0 ? "start" : i === xTickCount - 1 ? "end" : "middle";
    return `<text x="${x}" y="${H - 6}" text-anchor="${anchor}" fill="var(--text-muted)" font-size="10.5" class="tabular">${esc(formatClock(new Date(ms).toISOString()))}</text>`;
  }).join("");

  const gradId = `cg-${Math.random().toString(36).slice(2, 9)}`;
  const pathsSvg = validSeries.map((s, idx) => {
    if (s.points.length === 0) return "";
    if (s.points.length === 1) {
      const p = s.points[0];
      return `<circle cx="${xOf(p.ms).toFixed(1)}" cy="${yOf(p.value).toFixed(1)}" r="3.5" fill="${s.color}"/>`;
    }
    const coords = s.points.map((p) => `${xOf(p.ms).toFixed(1)},${yOf(p.value).toFixed(1)}`);
    const linePath = `M ${coords.join(" L ")}`;
    let area = "";
    if (idx === 0 && validSeries.length === 1) {
      const firstX = xOf(s.points[0].ms).toFixed(1);
      const lastX = xOf(s.points[s.points.length - 1].ms).toFixed(1);
      const baseY = (pad.top + plotH).toFixed(1);
      area = `
        <defs>
          <linearGradient id="${gradId}" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="${s.color}" stop-opacity="0.22"/>
            <stop offset="100%" stop-color="${s.color}" stop-opacity="0.01"/>
          </linearGradient>
        </defs>
        <path d="${linePath} L ${lastX},${baseY} L ${firstX},${baseY} Z" fill="url(#${gradId})"/>
      `;
    }
    return `${area}<path d="${linePath}" fill="none" stroke="${s.color}" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`;
  }).join("");

  const primary = validSeries[0];
  const stats = summarize(primary.points);
  const summaryHtml = validSeries.length === 1 && stats
    ? `<span class="tabular">${esc(t("metrics.min_avg_max", {
        min: formatValue(stats.min),
        avg: formatValue(stats.avg),
        max: formatValue(stats.max)
      }))}</span>`
    : validSeries.map((s) => {
        const last = s.points[s.points.length - 1];
        return `<span style="display:inline-flex;align-items:center;gap:5px"><span class="status-dot" style="background:${s.color}"></span><span>${esc(s.name)}: <strong class="tabular">${last ? esc(formatValue(last.value)) : "—"}</strong></span></span>`;
      }).join("");

  host.innerHTML = `
    <div class="panel chart-card">
      <div class="chart-head">
        <span class="chart-title">${esc(title)}</span>
        <div class="chart-summary">${summaryHtml}</div>
      </div>
      <div class="chart-stage">
        <svg class="chart-svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none">
          ${gridSvg}
          ${xTicksSvg}
          ${pathsSvg}
          <line class="chart-hover-line" x1="0" y1="${pad.top}" x2="0" y2="${pad.top + plotH}" stroke="var(--border-strong)" stroke-width="1" stroke-dasharray="3 3" visibility="hidden"/>
          ${validSeries.map((s, idx) => `<circle class="chart-hover-dot" data-series="${idx}" r="4" fill="${s.color}" stroke="var(--bg-surface)" stroke-width="1.5" visibility="hidden"/>`).join("")}
        </svg>
        <div class="chart-tooltip"></div>
      </div>
    </div>
  `;

  const stage = host.querySelector(".chart-stage");
  const svg = host.querySelector(".chart-svg");
  const hoverLine = host.querySelector(".chart-hover-line");
  const dots = host.querySelectorAll(".chart-hover-dot");
  const tooltip = host.querySelector(".chart-tooltip");
  if (!stage || !svg || !hoverLine || !tooltip) return;

  const findNearest = (pts, targetMs) => {
    if (!pts.length) return null;
    let loIdx = 0;
    let hiIdx = pts.length - 1;
    while (loIdx < hiIdx) {
      const mid = (loIdx + hiIdx) >> 1;
      if (pts[mid].ms < targetMs) loIdx = mid + 1;
      else hiIdx = mid;
    }
    if (loIdx > 0 && Math.abs(pts[loIdx - 1].ms - targetMs) < Math.abs(pts[loIdx].ms - targetMs)) {
      return pts[loIdx - 1];
    }
    return pts[loIdx];
  };

  let cachedRect = null;
  const measureRect = () => {
    cachedRect = svg.getBoundingClientRect();
    return cachedRect;
  };
  const onResize = () => { cachedRect = null; };
  window.addEventListener("resize", onResize, { passive: true, signal });
  // Scrolling moves the chart without a resize; drop the cached rect
  // so hover geometry stays aligned.
  window.addEventListener("scroll", onResize, { passive: true, capture: true, signal });

  const onMove = (clientX) => {
    if (!document.body.contains(svg)) {
      controller.abort();
      return;
    }
    const rect = cachedRect || measureRect();
    if (!rect.width) return;
    const svgX = ((clientX - rect.left) / rect.width) * W;
    if (svgX < pad.left || svgX > W - pad.right) {
      onLeave();
      return;
    }
    const targetMs = minMs + ((svgX - pad.left) / plotW) * (maxMs - minMs);
    const matches = validSeries.map((s) => findNearest(s.points, targetMs));
    const anchor = matches.find(Boolean);
    if (!anchor) return;

    const snappedX = xOf(anchor.ms);
    hoverLine.setAttribute("x1", snappedX.toFixed(1));
    hoverLine.setAttribute("x2", snappedX.toFixed(1));
    hoverLine.setAttribute("visibility", "visible");

    const lines = [`<div style="opacity:0.75">${esc(formatClock(anchor.at))}</div>`];
    validSeries.forEach((s, idx) => {
      const m = matches[idx];
      const dot = dots[idx];
      if (m && dot) {
        dot.setAttribute("cx", xOf(m.ms).toFixed(1));
        dot.setAttribute("cy", yOf(m.value).toFixed(1));
        dot.setAttribute("visibility", "visible");
        const prefix = validSeries.length > 1 ? `${esc(s.name)}: ` : "";
        lines.push(`<div class="tabular">${prefix}<strong>${esc(formatValue(m.value))}</strong></div>`);
      } else if (dot) {
        dot.setAttribute("visibility", "hidden");
      }
    });

    tooltip.innerHTML = lines.join("");
    const pxLeft = (snappedX / W) * rect.width;
    tooltip.style.left = `${Math.max(46, Math.min(rect.width - 46, pxLeft))}px`;
    tooltip.style.top = `${pad.top + 8}px`;
    tooltip.classList.add("is-visible");
  };

  const onLeave = () => {
    cachedRect = null;
    hoverLine.setAttribute("visibility", "hidden");
    dots.forEach((d) => d.setAttribute("visibility", "hidden"));
    tooltip.classList.remove("is-visible");
  };

  stage.addEventListener("mouseenter", measureRect, { passive: true, signal });
  stage.addEventListener("mousemove", (e) => onMove(e.clientX), { signal });
  stage.addEventListener("mouseleave", onLeave, { signal });
  stage.addEventListener("touchstart", (e) => {
    measureRect();
    if (e.touches && e.touches[0]) onMove(e.touches[0].clientX);
  }, { passive: true, signal });
  stage.addEventListener("touchmove", (e) => {
    if (e.touches && e.touches[0]) onMove(e.touches[0].clientX);
  }, { passive: true, signal });
  stage.addEventListener("touchend", onLeave, { signal });
  stage.addEventListener("touchcancel", onLeave, { signal });
  stage.addEventListener("pointercancel", onLeave, { signal });
}
