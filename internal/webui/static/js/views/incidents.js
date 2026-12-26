import { api } from "../api.js";
import { openIncidentWindowDialog } from "../components/modals.js";
import { showToast } from "../components/toast.js";
import { esc, formatBytes, formatDateTime, formatNumber, formatPercent, formatRelative, formatSeverity } from "../format.js";
import { safeT, t } from "../i18n.js";
import { icon } from "../icons.js";
import { refreshData, setSelectedDevice, store, syncUrlState } from "../state.js";

const STATES = ["all", "firing", "pending", "resolved"];

function formatIncidentValue(inc) {
  if (inc.metric === "disk_used_bytes") return formatBytes(inc.value);
  if (["cpu_percent", "memory_percent", "disk_percent", "battery_percent"].includes(inc.metric)) {
    return formatPercent(inc.value);
  }
  return formatNumber(inc.value, 2);
}

export function render(container, { onNavigate }) {
  const incidents = store.incidents || [];
  const devices = store.devices || [];
  const devMap = new Map(devices.map((d) => [d.id, d]));

  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(t("incidents.title"))}</h1>
        <p class="page-subtitle">${esc(t("incidents.sub"))}</p>
      </div>
      <div class="page-actions">
        <div class="segmented" role="group" aria-label="${esc(t("incidents.state_label"))}">
          ${STATES.map((s) => `
            <button type="button" class="segmented-btn ${store.incidentFilter === s ? "is-active" : ""}" data-inc-state="${s}">
              ${esc(t(`incidents.state_${s}`))}
            </button>
          `).join("")}
        </div>
        ${store.selectedDeviceId ? `
          <div class="segmented" role="group" aria-label="${esc(t("incidents.scope_label"))}">
            <button type="button" class="segmented-btn ${store.incidentScope === "all" ? "is-active" : ""}" data-inc-scope="all">${esc(t("incidents.scope_all"))}</button>
            <button type="button" class="segmented-btn ${store.incidentScope === "selected" ? "is-active" : ""}" data-inc-scope="selected">${esc(t("incidents.scope_selected"))}</button>
          </div>
        ` : ""}
      </div>
    </div>

    ${incidents.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("bell", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("incidents.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("incidents.empty_desc"))}</p>
      </div>
    ` : `
      <div class="adw-group">
        ${incidents.map((inc) => {
          const dev = devMap.get(inc.device_id);
          const nowMs = Date.now();
          const snoozed = inc.snooze_until && Date.parse(inc.snooze_until) > nowMs;
          const silenced = inc.silence_until && Date.parse(inc.silence_until) > nowMs;
          const resolved = inc.state === "resolved";
          return `
            <div class="adw-row" style="align-items:flex-start;flex-wrap:wrap">
              <div class="adw-row-main">
                <div class="adw-row-title">
                  <span class="pill pill-${esc(inc.severity)}">${esc(formatSeverity(inc.severity))}</span>
                  <span>${esc(inc.rule_name)}</span>
                  <span class="pill ${inc.state === "firing" ? "pill-unresponsive" : inc.state === "pending" ? "pill-late" : "pill-online"}">${esc(safeT(`incidents.state_${inc.state}`, inc.state))}</span>
                  ${dev ? `<button type="button" class="btn btn-ghost btn-sm" style="padding:2px 6px;min-height:22px" data-inc-dev="${esc(dev.id)}">${esc(dev.name)}</button>` : ""}
                </div>
                <div class="adw-row-desc" style="margin-top:5px;display:flex;flex-wrap:wrap;gap:8px;align-items:center">
                  <span class="tabular">${esc(t("incidents.since", { time: formatRelative(inc.firing_since || inc.first_seen_at) }))}</span>
                  ${inc.value !== undefined && inc.value !== null ? `<span class="pill tabular">${esc(t("incidents.value", { val: formatIncidentValue(inc) }))}</span>` : ""}
                  ${inc.acked_at ? `<span class="pill pill-accent">${esc(t("incidents.acked"))}</span>` : ""}
                  ${snoozed ? `<span class="pill" title="${esc(inc.snooze_reason || "")}">${esc(t("incidents.snoozed_until", { time: formatDateTime(inc.snooze_until) }))}</span>` : ""}
                  ${silenced ? `<span class="pill" title="${esc(inc.silence_reason || "")}">${esc(t("incidents.silenced_until", { time: formatDateTime(inc.silence_until) }))}${inc.silence_reason ? ` · ${esc(inc.silence_reason)}` : ""}</span>` : ""}
                </div>
              </div>
              ${resolved ? "" : `
                <div class="adw-row-end">
                  <button type="button" class="btn btn-secondary btn-sm" data-ack="${esc(inc.id)}" ${inc.acked_at ? "disabled" : ""}>
                    ${icon("check", "icon-sm")}
                    <span>${esc(t("incidents.ack"))}</span>
                  </button>
                  <button type="button" class="btn btn-secondary btn-sm" data-snooze="${esc(inc.id)}">
                    ${esc(t("incidents.snooze"))}
                  </button>
                  <button type="button" class="btn btn-secondary btn-sm" data-silence="${esc(inc.id)}">
                    ${esc(t("incidents.silence"))}
                  </button>
                </div>
              `}
            </div>
          `;
        }).join("")}
      </div>
      ${incidents.length >= 500 ? `<p class="section-subtitle" style="margin-top:10px">${esc(t("incidents.capped"))}</p>` : ""}
    `}
  `;

  container.querySelectorAll("[data-inc-state]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.incidentFilter = btn.dataset.incState;
      syncUrlState();
      refreshData(true);
    });
  });

  container.querySelectorAll("[data-inc-scope]").forEach((btn) => {
    btn.addEventListener("click", () => {
      store.incidentScope = btn.dataset.incScope;
      syncUrlState();
      refreshData(true);
    });
  });

  container.querySelectorAll("[data-inc-dev]").forEach((btn) => {
    btn.addEventListener("click", () => {
      setSelectedDevice(btn.dataset.incDev);
      onNavigate("overview");
    });
  });

  container.querySelectorAll("[data-ack]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      btn.disabled = true;
      btn.dataset.busy = "true";
      try {
        await api.ackIncident(btn.dataset.ack);
        showToast(t("incidents.acked"), "success");
        await refreshData(true);
      } catch (err) {
        showToast(err.message || t("common.unknown_error"), "error");
        btn.disabled = false;
      } finally {
        delete btn.dataset.busy;
      }
    });
  });

  container.querySelectorAll("[data-snooze]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const inc = incidents.find((x) => x.id === btn.dataset.snooze);
      if (inc) {
        openIncidentWindowDialog({ mode: "snooze", incident: inc, onDone: () => refreshData(true) });
      }
    });
  });

  container.querySelectorAll("[data-silence]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const inc = incidents.find((x) => x.id === btn.dataset.silence);
      if (inc) {
        openIncidentWindowDialog({ mode: "silence", incident: inc, onDone: () => refreshData(true) });
      }
    });
  });
}
