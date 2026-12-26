import { esc, formatCause, formatDateTime, formatRelative } from "../format.js";
import { safeT, t } from "../i18n.js";
import { icon } from "../icons.js";
import { refreshData, setSelectedDevice, store, syncUrlState } from "../state.js";

const WINDOWS = ["24h", "7d", "30d", "all"];
const CATEGORIES = ["all", "contact", "system", "ingest", "maintenance"];

function eventCategory(type) {
  switch (type) {
    case "device_seen":
    case "contact_late":
    case "contact_unresponsive":
    case "contact_recovered":
    case "server_correlated_outage":
      return "contact";
    case "reboot_detected":
    case "agent_restarted":
    case "suspend_resumed":
    case "device_revoked":
      return "system";
    case "report_duplicate":
    case "ingest_rejected":
      return "ingest";
    case "maintenance_started":
    case "maintenance_ended":
      return "maintenance";
    default:
      return "system";
  }
}

function eventIcon(type) {
  switch (type) {
    case "contact_unresponsive":
    case "ingest_rejected":
    case "server_correlated_outage":
      return "alertTriangle";
    case "contact_recovered":
    case "device_seen":
      return "check";
    case "reboot_detected":
    case "agent_restarted":
      return "refresh";
    default:
      return "clock";
  }
}

export function render(container) {
  const dev = store.devices.find((d) => d.id === store.selectedDeviceId) ||
    (store.deviceDetail?.id === store.selectedDeviceId ? store.deviceDetail : null);
  if (!dev) {
    const devices = store.devices || [];
    container.innerHTML = `
      <div class="page-head">
        <div>
          <h1 class="page-title">${esc(t("timeline.pick_device"))}</h1>
          <p class="page-subtitle">${esc(t("metrics.pick_device_desc"))}</p>
        </div>
      </div>
      ${devices.length === 0 ? `
        <div class="panel empty-state">
          <div class="empty-icon">${icon("clock", "icon-lg")}</div>
          <h2 class="empty-title">${esc(t("overview.empty_title"))}</h2>
          <p class="empty-desc">${esc(t("overview.empty_desc"))}</p>
        </div>
      ` : `
        <div class="adw-group">
          ${devices.map((d) => `
            <button type="button" class="adw-row adw-row-interactive" data-tl-pick="${esc(d.id)}">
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
    container.querySelectorAll("[data-tl-pick]").forEach((el) => {
      el.addEventListener("click", () => {
        setSelectedDevice(el.dataset.tlPick);
        refreshData(true);
      });
    });
    return;
  }

  const events = [...(store.timeline || [])]
    .reverse()
    .filter((ev) => store.timelineCategory === "all" || eventCategory(ev.type) === store.timelineCategory);

  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(t("timeline.title"))} · ${esc(dev.name)}</h1>
        <p class="page-subtitle">${esc(t("timeline.sub"))}</p>
      </div>
      <div class="page-actions">
        <div class="segmented" role="group" aria-label="${esc(t("timeline.window_label"))}">
          ${WINDOWS.map((w) => `
            <button type="button" class="segmented-btn ${store.timelineWindow === w ? "is-active" : ""}" data-tl-win="${w}">
              ${esc(w === "all" ? t("timeline.filter_all") : w)}
            </button>
          `).join("")}
        </div>
        <div class="segmented" role="group" aria-label="${esc(t("timeline.category_label"))}">
          ${CATEGORIES.map((c) => `
            <button type="button" class="segmented-btn ${store.timelineCategory === c ? "is-active" : ""}" data-tl-cat="${c}">
              ${esc(t(`timeline.filter_${c}`))}
            </button>
          `).join("")}
        </div>
      </div>
    </div>

    ${events.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("clock", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("timeline.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("timeline.empty_desc"))}</p>
      </div>
    ` : `
      <div class="adw-group">
        ${events.map((ev) => {
          // Retrospective gap causes arrive as segment_* data on
          // contact_recovered (docs/CONTRACT.md); present them as a
          // formatted cause pill instead of raw key=value pills.
          const segCause = ev.data?.segment_cause;
          const segConfidence = ev.data?.segment_confidence;
          const pillCause = ev.cause || segCause;
          const pillConfidence = ev.confidence || segConfidence;
          const dataEntries = Object.entries(ev.data || {})
            .filter(([k]) => k !== "segment_cause" && k !== "segment_confidence");
          const evTitle = t(`timeline.ev.${ev.type}`);
          return `
            <div class="timeline-item">
              <span class="timeline-icon">${icon(eventIcon(ev.type), "icon-sm")}</span>
              <div class="timeline-body">
                <div class="timeline-head">
                  <span class="timeline-title">${esc(evTitle === `timeline.ev.${ev.type}` ? ev.type : evTitle)}</span>
                  <span class="timeline-time tabular" title="${esc(formatDateTime(ev.at))}">${esc(formatDateTime(ev.at))} · ${esc(formatRelative(ev.at))}</span>
                </div>
                ${(pillCause || dataEntries.length > 0) ? `
                  <div class="timeline-meta">
                    ${pillCause ? `<span class="pill">${esc(formatCause(pillCause, pillConfidence))}</span>` : ""}
                    ${dataEntries.map(([k, v]) => `<span class="pill mono">${esc(k)}=${esc(String(v))}</span>`).join("")}
                  </div>
                ` : ""}
              </div>
            </div>
          `;
        }).join("")}
      </div>
      ${(store.timeline || []).length >= 1000 ? `<p class="section-subtitle" style="margin-top:10px">${esc(t("timeline.capped"))}</p>` : ""}
    `}
  `;

  container.querySelectorAll("[data-tl-win]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.timelineWindow = btn.dataset.tlWin;
      syncUrlState();
      refreshData(true);
    });
  });

  container.querySelectorAll("[data-tl-cat]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.timelineCategory = btn.dataset.tlCat;
      syncUrlState();
      render(container);
    });
  });
}
