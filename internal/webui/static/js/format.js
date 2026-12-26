import { getLang, safeT, t } from "./i18n.js";

export function esc(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

// Copies text, falling back to a temporary textarea on non-secure
// origins (plain HTTP off-loopback) where navigator.clipboard is
// undefined. Returns true on success.
export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch (_) {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch (_) {}
    ta.remove();
    return ok;
  }
}

export function formatClock(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const locale = getLang() === "pt-BR" ? "pt-BR" : "en-US";
  return d.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", hour12: false });
}

export function formatDateTime(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const locale = getLang() === "pt-BR" ? "pt-BR" : "en-US";
  return d.toLocaleString(locale, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false
  });
}

export function formatRelative(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const diffSec = Math.max(0, Math.floor((Date.now() - d.getTime()) / 1000));
  const pt = getLang() === "pt-BR";
  if (diffSec < 5) return pt ? "agora" : "just now";
  if (diffSec < 60) return pt ? `há ${diffSec}s` : `${diffSec}s ago`;
  const min = Math.floor(diffSec / 60);
  if (min < 60) return pt ? `há ${min}m` : `${min}m ago`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return pt ? `há ${hr}h` : `${hr}h ago`;
  const day = Math.floor(hr / 24);
  return pt ? `há ${day}d` : `${day}d ago`;
}

export function formatDurationSeconds(sec) {
  if (sec === null || sec === undefined || Number.isNaN(Number(sec))) return "—";
  const s = Math.max(0, Math.floor(Number(sec)));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  const remS = s % 60;
  if (m < 60) return remS > 0 ? `${m}m ${remS}s` : `${m}m`;
  const h = Math.floor(m / 60);
  const remM = m % 60;
  if (h < 24) return remM > 0 ? `${h}h ${remM}m` : `${h}h`;
  const d = Math.floor(h / 24);
  const remH = h % 24;
  return remH > 0 ? `${d}d ${remH}h` : `${d}d`;
}

const nfCache = new Map();

function numberFormatter(decimals) {
  const locale = getLang() === "pt-BR" ? "pt-BR" : "en-US";
  const key = `${locale}:${decimals}`;
  let fmt = nfCache.get(key);
  if (!fmt) {
    fmt = new Intl.NumberFormat(locale, {
      minimumFractionDigits: decimals,
      maximumFractionDigits: decimals
    });
    nfCache.set(key, fmt);
  }
  return fmt;
}

export function formatNumber(val, decimals = 1) {
  if (val === null || val === undefined || Number.isNaN(Number(val))) return "—";
  return numberFormatter(decimals).format(Number(val));
}

export function formatBytes(bytes) {
  if (bytes === null || bytes === undefined || Number.isNaN(Number(bytes))) return t("overview.not_reported");
  let v = Number(bytes);
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let idx = 0;
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024;
    idx++;
  }
  if (idx === 0) return `${numberFormatter(0).format(Math.round(v))}\u00a0B`;
  return `${numberFormatter(v >= 100 ? 0 : 1).format(v)}\u00a0${units[idx]}`;
}

export function formatRate(bytesPerSec) {
  if (bytesPerSec === null || bytesPerSec === undefined || Number.isNaN(Number(bytesPerSec))) return "—";
  return `${formatBytes(bytesPerSec)}/s`;
}

export function formatPercent(val) {
  if (val === null || val === undefined || Number.isNaN(Number(val))) return t("overview.not_reported");
  return `${numberFormatter(1).format(Number(val))}%`;
}

export function statusPillClass(contactState) {
  switch (contactState) {
    case "online": return "pill-online";
    case "late": return "pill-late";
    case "unresponsive": return "pill-unresponsive";
    case "paused_expected": return "pill-paused";
    default: return "";
  }
}

export function bannerClass(contactState) {
  switch (contactState) {
    case "online": return "is-online";
    case "late": return "is-late";
    case "unresponsive": return "is-unresponsive";
    case "paused_expected": return "is-paused";
    default: return "";
  }
}

export function formatCause(cause, confidence) {
  if (!cause || cause === "unknown") return t("cause.unknown");
  const label = safeT(`cause.${cause}`, cause);
  if (!confidence || confidence === "none") return label;
  return `${label} (${safeT(`confidence.${confidence}`, confidence)})`;
}

export function formatSeverity(severity) {
  return safeT(`severity.${severity}`, severity || "");
}

// Honest contact-state summary per docs/CONTRACT.md.
export function formatContactBanner(dev) {
  const since = formatClock(dev.contact_since);
  switch (dev.contact_state) {
    case "online":
      return t("banner.online", { ago: formatRelative(dev.last_seen_at) });
    case "late":
      return t("banner.late", { time: since });
    case "unresponsive":
      if (!dev.cause || dev.cause === "unknown") {
        return t("banner.unresponsive_unknown", { time: since });
      }
      return t("banner.unresponsive_known", {
        time: since,
        cause: formatCause(dev.cause, dev.cause_confidence)
      });
    case "paused_expected":
      return t("banner.paused", { time: since });
    case "gracefully_off":
      return t("banner.gracefully_off", { time: since });
    case "retired":
      return t("banner.retired", { time: formatDateTime(dev.revoked_at || dev.contact_since) });
    case "unknown_never_seen":
    default:
      return t("banner.never_seen");
  }
}
