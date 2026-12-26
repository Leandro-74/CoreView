import { api } from "../api.js";
import { openConfirmDialog, openRuleDialog } from "../components/modals.js";
import { showToast } from "../components/toast.js";
import { esc, formatSeverity } from "../format.js";
import { safeT, t } from "../i18n.js";
import { icon } from "../icons.js";
import { refreshData, store } from "../state.js";

const OP_SYMBOLS = { gt: ">", gte: "≥", lt: "<", lte: "≤" };

function describeRule(r, devMap) {
  const scope = r.device_id ? (devMap.get(r.device_id)?.name || r.device_id) : t("rules.all_devices");
  if (r.type === "heartbeat_loss") {
    return `${t("rules.type.heartbeat_loss")} · ${scope}`;
  }
  const op = OP_SYMBOLS[r.operator] || r.operator;
  return `${safeT(`rules.metric.${r.metric}`, r.metric)} ${op} ${r.threshold} · ${scope} · ${t("rules.for_duration", { sec: r.for_seconds })}`;
}

function toRulePayload(rule, overrides = {}) {
  return {
    name: rule.name,
    device_id: rule.device_id || "",
    type: rule.type,
    metric: rule.metric || "",
    operator: rule.operator || "",
    threshold: rule.threshold ?? 0,
    severity: rule.severity,
    for_seconds: rule.for_seconds ?? 0,
    hysteresis: rule.hysteresis ?? 0,
    keep_firing_for_seconds: rule.keep_firing_for_seconds ?? 0,
    repeat_interval_seconds: rule.repeat_interval_seconds || 14400,
    enabled: Boolean(rule.enabled),
    ...overrides
  };
}

export function render(container) {
  const rules = store.rules || [];
  const devices = store.devices || [];
  const devMap = new Map(devices.map((d) => [d.id, d]));

  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(t("rules.title"))}</h1>
        <p class="page-subtitle">${esc(t("rules.sub"))}</p>
      </div>
      <div class="page-actions">
        <button type="button" class="btn btn-primary" id="new-rule-btn">
          ${icon("plus", "icon-sm")}
          <span>${esc(t("rules.new"))}</span>
        </button>
      </div>
    </div>

    ${rules.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("shield", "icon-lg")}</div>
        <h2 class="empty-title">${esc(t("rules.empty_title"))}</h2>
        <p class="empty-desc">${esc(t("rules.empty_desc"))}</p>
        <button type="button" class="btn btn-primary" id="empty-new-rule-btn" style="margin-top:6px">
          ${icon("plus", "icon-sm")}
          <span>${esc(t("rules.new"))}</span>
        </button>
      </div>
    ` : `
      <div class="adw-group">
        ${rules.map((r) => `
          <div class="adw-row">
            <div class="adw-row-main">
              <div class="adw-row-title">
                <span translate="no">${esc(r.name)}</span>
                <span class="pill pill-${esc(r.severity)}">${esc(formatSeverity(r.severity))}</span>
              </div>
              <div class="adw-row-desc tabular" translate="no">${esc(describeRule(r, devMap))}</div>
            </div>
            <div class="adw-row-end">
              <button type="button" class="switch" role="switch" aria-checked="${r.enabled ? "true" : "false"}" data-toggle-rule="${esc(r.id)}" aria-label="${esc(t("rules.toggle", { name: r.name }))}"></button>
              <button type="button" class="btn btn-ghost btn-icon" data-edit-rule="${esc(r.id)}" title="${esc(t("common.edit"))}" aria-label="${esc(t("common.edit"))}">${icon("edit", "icon-sm")}</button>
              <button type="button" class="btn btn-ghost btn-icon" data-del-rule="${esc(r.id)}" title="${esc(t("common.delete"))}" aria-label="${esc(t("common.delete"))}">${icon("trash", "icon-sm")}</button>
            </div>
          </div>
        `).join("")}
      </div>
    `}
  `;

  const openCreate = () => openRuleDialog({ rule: null, devices, onDone: () => refreshData(true) });
  container.querySelector("#new-rule-btn")?.addEventListener("click", openCreate);
  container.querySelector("#empty-new-rule-btn")?.addEventListener("click", openCreate);

  container.querySelectorAll("[data-toggle-rule]").forEach((sw) => {
    sw.addEventListener("click", async () => {
      const rule = rules.find((x) => x.id === sw.dataset.toggleRule);
      if (!rule) return;
      sw.disabled = true;
      sw.dataset.busy = "true";
      try {
        await api.updateRule(rule.id, toRulePayload(rule, { enabled: !rule.enabled }));
        await refreshData(true);
      } catch (err) {
        showToast(err.message || t("common.unknown_error"), "error");
        sw.disabled = false;
      } finally {
        delete sw.dataset.busy;
      }
    });
  });

  container.querySelectorAll("[data-edit-rule]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const rule = rules.find((x) => x.id === btn.dataset.editRule);
      if (rule) openRuleDialog({ rule, devices, onDone: () => refreshData(true) });
    });
  });

  container.querySelectorAll("[data-del-rule]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const rule = rules.find((x) => x.id === btn.dataset.delRule);
      if (!rule) return;
      openConfirmDialog({
        title: t("common.delete"),
        body: t("rules.delete_confirm", { name: rule.name }),
        confirmLabel: t("common.delete"),
        danger: true,
        onConfirm: async () => {
          await api.deleteRule(rule.id);
          showToast(t("rules.deleted"), "success");
          await refreshData(true);
        }
      });
    });
  });
}
