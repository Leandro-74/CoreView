import { api, ApiError } from "../api.js";
import { copyText, esc, formatDurationSeconds } from "../format.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { renderQrSvg } from "../qr.js";
import { showToast } from "./toast.js";
import { widgetDescription, widgetTitle } from "./widgets.js";

let dialogController = null;

function dialogEl() {
  return document.getElementById("app-dialog");
}

export function closeDialog() {
  dialogController?.abort();
  dialogController = null;
  const dlg = dialogEl();
  if (!dlg) return;
  if (dlg.open) dlg.close();
  // Dialog content can hold secrets (enrollment codes); never leave
  // it in the DOM after close.
  dlg.innerHTML = "";
}

function showDialogHtml(html, onMount) {
  const dlg = dialogEl();
  if (!dlg) return;
  dialogController?.abort();
  dialogController = new AbortController();
  const { signal } = dialogController;

  dlg.innerHTML = html;
  const heading = dlg.querySelector(".dialog-title");
  if (heading) {
    if (!heading.id) heading.id = "app-dialog-title";
    dlg.setAttribute("aria-labelledby", heading.id);
  }
  dlg.querySelectorAll("[data-dlg-close]").forEach((btn) => {
    btn.addEventListener("click", closeDialog, { signal });
  });
  dlg.addEventListener("click", (e) => {
    if (e.target === dlg) closeDialog();
  }, { signal });
  // Esc/native close bypasses closeDialog(); clear content either way.
  dlg.addEventListener("close", () => {
    dlg.innerHTML = "";
    dialogController?.abort();
    dialogController = null;
  }, { signal });
  if (!dlg.open) dlg.showModal();
  if (onMount) onMount(dlg, signal);
}

function toLocalInputValue(date) {
  const pad = (n) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function openConfirmDialog({ title, body, confirmLabel, danger = true, onConfirm }) {
  showDialogHtml(`
    <div class="dialog-head">
      <h2 class="dialog-title">${esc(title)}</h2>
      <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
    </div>
    <div class="dialog-body">
      <p style="font-size:13.5px;color:var(--text-secondary)">${esc(body)}</p>
      <div class="field-error" id="confirm-err"></div>
    </div>
    <div class="dialog-foot">
      <button type="button" class="btn btn-secondary" data-dlg-close>${esc(t("common.cancel"))}</button>
      <button type="button" class="btn ${danger ? "btn-danger-solid" : "btn-primary"}" id="confirm-ok-btn">${esc(confirmLabel)}</button>
    </div>
  `, (dlg) => {
    const btn = dlg.querySelector("#confirm-ok-btn");
    const errEl = dlg.querySelector("#confirm-err");
    btn?.addEventListener("click", async () => {
      btn.disabled = true;
      errEl.textContent = "";
      try {
        await onConfirm();
        closeDialog();
      } catch (err) {
        errEl.textContent = err.message || t("common.unknown_error");
        btn.disabled = false;
      }
    });
  });
}

export function openIncidentWindowDialog({ mode, incident, onDone }) {
  const isSilence = mode === "silence";
  const presets = isSilence
    ? [
        { label: "1h", mins: 60 },
        { label: "4h", mins: 240 },
        { label: "24h", mins: 1440 },
        { label: "7d", mins: 10080 }
      ]
    : [
        { label: "30m", mins: 30 },
        { label: "1h", mins: 60 },
        { label: "4h", mins: 240 },
        { label: "24h", mins: 1440 }
      ];

  let activeMins = presets[1].mins;
  const defaultUntil = new Date(Date.now() + activeMins * 60000);

  showDialogHtml(`
    <div class="dialog-head">
      <h2 class="dialog-title">${esc(isSilence ? t("incidents.silence_title") : t("incidents.snooze_title"))}</h2>
      <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
    </div>
    <form id="inc-win-form">
      <div class="dialog-body">
        <div style="font-size:13px;color:var(--text-secondary)">${esc(incident.rule_name)}</div>

        <div class="field">
          <span class="field-label">${esc(t("incidents.duration"))}</span>
          <div class="segmented" style="align-self:flex-start">
            ${presets.map((p) => `
              <button type="button" class="segmented-btn ${p.mins === activeMins ? "is-active" : ""}" data-mins="${p.mins}">${p.label}</button>
            `).join("")}
          </div>
        </div>

        <div class="field">
          <label class="field-label" for="inc-until">${esc(t("incidents.custom_until"))}</label>
          <input class="input tabular" id="inc-until" name="until" type="datetime-local" value="${esc(toLocalInputValue(defaultUntil))}" required>
        </div>

        <div class="field">
          <label class="field-label" for="inc-reason">${esc(t("incidents.reason"))}</label>
          <input class="input" id="inc-reason" name="reason" type="text" autocomplete="off" placeholder="${esc(isSilence ? "" : t("incidents.reason_optional"))}" ${isSilence ? "required" : ""}>
          ${isSilence ? `<span class="field-hint">${esc(t("incidents.reason_required"))}</span>` : ""}
        </div>

        <div class="field-error" id="inc-win-err" role="alert" aria-live="polite"></div>
      </div>
      <div class="dialog-foot">
        <button type="button" class="btn btn-secondary" data-dlg-close>${esc(t("common.cancel"))}</button>
        <button type="submit" class="btn btn-primary" id="inc-win-submit">${esc(isSilence ? t("incidents.confirm_silence") : t("incidents.confirm_snooze"))}</button>
      </div>
    </form>
  `, (dlg) => {
    const untilInput = dlg.querySelector("#inc-until");
    const reasonInput = dlg.querySelector("#inc-reason");
    const errEl = dlg.querySelector("#inc-win-err");
    const submitBtn = dlg.querySelector("#inc-win-submit");

    dlg.querySelectorAll("[data-mins]").forEach((btn) => {
      btn.addEventListener("click", () => {
        dlg.querySelectorAll("[data-mins]").forEach((b) => b.classList.remove("is-active"));
        btn.classList.add("is-active");
        const mins = Number(btn.dataset.mins);
        untilInput.value = toLocalInputValue(new Date(Date.now() + mins * 60000));
      });
    });

    dlg.querySelector("#inc-win-form")?.addEventListener("submit", async (e) => {
      e.preventDefault();
      errEl.textContent = "";
      const dt = new Date(untilInput.value);
      if (Number.isNaN(dt.getTime()) || dt.getTime() <= Date.now()) {
        errEl.textContent = t("incidents.err_future");
        untilInput.focus();
        return;
      }
      const reason = reasonInput.value.trim();
      if (isSilence && !reason) {
        errEl.textContent = t("incidents.reason_required");
        reasonInput.focus();
        return;
      }
      submitBtn.disabled = true;
      try {
        if (isSilence) {
          await api.silenceIncident(incident.id, dt.toISOString(), reason);
        } else {
          await api.snoozeIncident(incident.id, dt.toISOString(), reason);
        }
        closeDialog();
        onDone?.();
      } catch (err) {
        errEl.textContent = err.message || t("common.unknown_error");
        submitBtn.disabled = false;
      }
    });
  });
}

const METRICS = [
  { value: "cpu_percent", labelKey: "rules.metric.cpu_percent" },
  { value: "cpu_temp_c", labelKey: "rules.metric.cpu_temp_c" },
  { value: "cpu_power_w", labelKey: "rules.metric.cpu_power_w" },
  { value: "cpu_freq_mhz", labelKey: "rules.metric.cpu_freq_mhz" },
  { value: "memory_percent", labelKey: "rules.metric.memory_percent" },
  { value: "disk_percent", labelKey: "rules.metric.disk_percent" },
  { value: "disk_used_bytes", labelKey: "rules.metric.disk_used_bytes" },
  { value: "battery_percent", labelKey: "rules.metric.battery_percent" },
  { value: "load_avg_1", labelKey: "rules.metric.load_avg_1" },
  { value: "gpu.0.util_percent", labelKey: "rules.metric.gpu_util" },
  { value: "gpu.0.temp_c", labelKey: "rules.metric.gpu_temp" },
  { value: "gpu.0.vram_percent", labelKey: "rules.metric.gpu_vram" },
  { value: "gpu.0.power_w", labelKey: "rules.metric.gpu_power" },
  { value: "gpu.0.freq_mhz", labelKey: "rules.metric.gpu_freq" }
];

const OPERATORS = [
  { value: "gt", label: ">" },
  { value: "gte", label: ">=" },
  { value: "lt", label: "<" },
  { value: "lte", label: "<=" }
];

export function openRuleDialog({ rule, devices, onDone }) {
  const isEdit = Boolean(rule);
  const initial = rule || {
    name: "",
    type: "metric_threshold",
    device_id: "",
    metric: "cpu_percent",
    operator: "gt",
    threshold: 85,
    severity: "warning",
    for_seconds: 60,
    hysteresis: 0,
    keep_firing_for_seconds: 0,
    repeat_interval_seconds: 14400,
    enabled: true
  };

  const hasUnknownDevice = Boolean(initial.device_id) &&
    !(devices || []).some((d) => d.id === initial.device_id);
  const currentMetric = initial.metric || "cpu_percent";
  const isKnownMetric = METRICS.some((m) => m.value === currentMetric);

  showDialogHtml(`
    <div class="dialog-head">
      <h2 class="dialog-title">${esc(isEdit ? t("rules.edit") : t("rules.new"))}</h2>
      <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
    </div>
    <form id="rule-form">
      <div class="dialog-body">
        <div class="field">
          <label class="field-label" for="rule-name">${esc(t("rules.field.name"))}</label>
          <input class="input" id="rule-name" name="name" type="text" autocomplete="off" value="${esc(initial.name)}" required>
        </div>

        <div class="form-grid-2">
          <div class="field">
            <label class="field-label" for="rule-type">${esc(t("rules.field.type"))}</label>
            <select class="select" id="rule-type" name="type">
              <option value="metric_threshold" ${initial.type === "metric_threshold" ? "selected" : ""}>${esc(t("rules.type.metric_threshold"))}</option>
              <option value="heartbeat_loss" ${initial.type === "heartbeat_loss" ? "selected" : ""}>${esc(t("rules.type.heartbeat_loss"))}</option>
            </select>
          </div>
          <div class="field">
            <label class="field-label" for="rule-severity">${esc(t("rules.field.severity"))}</label>
            <select class="select" id="rule-severity" name="severity">
              <option value="info" ${initial.severity === "info" ? "selected" : ""}>${esc(t("severity.info"))}</option>
              <option value="warning" ${initial.severity === "warning" ? "selected" : ""}>${esc(t("severity.warning"))}</option>
              <option value="critical" ${initial.severity === "critical" ? "selected" : ""}>${esc(t("severity.critical"))}</option>
            </select>
          </div>
        </div>

        <div class="field">
          <label class="field-label" for="rule-device">${esc(t("rules.field.device"))}</label>
          <select class="select" id="rule-device" name="device_id">
            <option value="" ${!initial.device_id ? "selected" : ""}>${esc(t("rules.all_devices"))}</option>
            ${hasUnknownDevice ? `<option value="${esc(initial.device_id)}" selected>${esc(initial.device_id)}</option>` : ""}
            ${(devices || []).map((d) => `
              <option value="${esc(d.id)}" ${initial.device_id === d.id ? "selected" : ""}>${esc(d.name)}</option>
            `).join("")}
          </select>
        </div>

        <div id="rule-metric-fields" style="display:${initial.type === "heartbeat_loss" ? "none" : "flex"};flex-direction:column;gap:12px">
          <div class="form-grid-2">
            <div class="field">
              <label class="field-label" for="rule-metric">${esc(t("rules.field.metric"))}</label>
              <select class="select" id="rule-metric" name="metric">
                ${METRICS.map((m) => `<option value="${m.value}" ${currentMetric === m.value ? "selected" : ""}>${esc(t(m.labelKey))}</option>`).join("")}
                <option value="__custom__" ${!isKnownMetric ? "selected" : ""}>${esc(t("rules.metric.custom"))}</option>
              </select>
            </div>
            <div class="field">
              <label class="field-label" for="rule-op">${esc(t("rules.field.operator"))}</label>
              <select class="select" id="rule-op" name="operator">
                ${OPERATORS.map((o) => `<option value="${o.value}" ${(initial.operator || "gt") === o.value ? "selected" : ""}>${esc(o.label)}</option>`).join("")}
              </select>
            </div>
          </div>

          <div class="field" id="rule-custom-metric-wrap" style="display:${!isKnownMetric ? "flex" : "none"}">
            <label class="field-label" for="rule-custom-metric">${esc(t("rules.field.custom_metric"))}</label>
            <input class="input mono" id="rule-custom-metric" type="text" autocomplete="off" placeholder="gpu.0.temp_c or ext.sensor.temp" value="${esc(!isKnownMetric ? currentMetric : "")}">
          </div>

          <div class="form-grid-2">
            <div class="field">
              <label class="field-label" for="rule-threshold">${esc(t("rules.field.threshold"))}</label>
              <input class="input tabular" id="rule-threshold" name="threshold" type="number" inputmode="decimal" step="any" value="${esc(initial.threshold)}">
            </div>
            <div class="field">
              <label class="field-label" for="rule-hysteresis">${esc(t("rules.field.hysteresis"))}</label>
              <input class="input tabular" id="rule-hysteresis" name="hysteresis" type="number" inputmode="decimal" min="0" step="any" value="${esc(initial.hysteresis)}">
            </div>
          </div>
        </div>

        <div id="rule-heartbeat-note" class="field-hint" style="display:${initial.type === "heartbeat_loss" ? "block" : "none"}">
          ${esc(t("rules.heartbeat_note"))}
        </div>

        <div class="form-grid-2">
          <div class="field">
            <label class="field-label" for="rule-for">${esc(t("rules.field.for_seconds"))}</label>
            <input class="input tabular" id="rule-for" name="for_seconds" type="number" inputmode="numeric" min="0" step="1" value="${esc(initial.for_seconds)}">
          </div>
          <div class="field">
            <label class="field-label" for="rule-repeat">${esc(t("rules.field.repeat"))}</label>
            <input class="input tabular" id="rule-repeat" name="repeat_interval_seconds" type="number" inputmode="numeric" min="1" step="1" value="${esc(initial.repeat_interval_seconds || 14400)}">
          </div>
          <div class="field">
            <label class="field-label" for="rule-keep-firing">${esc(t("rules.field.keep_firing"))}</label>
            <input class="input tabular" id="rule-keep-firing" name="keep_firing_for_seconds" type="number" inputmode="numeric" min="0" step="1" value="${esc(initial.keep_firing_for_seconds || 0)}">
          </div>
        </div>

        <div class="adw-row" style="padding:10px 12px;border:1px solid var(--border-subtle);border-radius:var(--radius-sm)">
          <span id="rule-enabled-label" style="font-size:13px;font-weight:500">${esc(t("rules.field.enabled"))}</span>
          <button type="button" class="switch" id="rule-enabled-sw" role="switch" aria-labelledby="rule-enabled-label" aria-checked="${initial.enabled ? "true" : "false"}"></button>
        </div>

        <div class="field-error" id="rule-err" role="alert" aria-live="polite"></div>
      </div>
      <div class="dialog-foot">
        <button type="button" class="btn btn-secondary" data-dlg-close>${esc(t("common.cancel"))}</button>
        <button type="submit" class="btn btn-primary" id="rule-save-btn">${esc(t("common.save"))}</button>
      </div>
    </form>
  `, (dlg) => {
    const typeSel = dlg.querySelector("#rule-type");
    const metricSel = dlg.querySelector("#rule-metric");
    const customWrap = dlg.querySelector("#rule-custom-metric-wrap");
    const customInput = dlg.querySelector("#rule-custom-metric");
    const metricWrap = dlg.querySelector("#rule-metric-fields");
    const hbNote = dlg.querySelector("#rule-heartbeat-note");
    const enabledSw = dlg.querySelector("#rule-enabled-sw");
    const errEl = dlg.querySelector("#rule-err");
    const saveBtn = dlg.querySelector("#rule-save-btn");

    metricSel?.addEventListener("change", () => {
      if (customWrap) customWrap.style.display = metricSel.value === "__custom__" ? "flex" : "none";
    });

    typeSel?.addEventListener("change", () => {
      const hb = typeSel.value === "heartbeat_loss";
      metricWrap.style.display = hb ? "none" : "flex";
      hbNote.style.display = hb ? "block" : "none";
    });

    enabledSw?.addEventListener("click", () => {
      const next = enabledSw.getAttribute("aria-checked") !== "true";
      enabledSw.setAttribute("aria-checked", String(next));
    });

    dlg.querySelector("#rule-form")?.addEventListener("submit", async (e) => {
      e.preventDefault();
      errEl.textContent = "";
      const type = typeSel.value;
      const chosenMetric = metricSel.value === "__custom__" ? (customInput?.value.trim() || "") : metricSel.value;
      const payload = {
        name: dlg.querySelector("#rule-name").value.trim(),
        device_id: dlg.querySelector("#rule-device").value,
        type,
        metric: type === "metric_threshold" ? chosenMetric : "",
        operator: type === "metric_threshold" ? dlg.querySelector("#rule-op").value : "",
        threshold: type === "metric_threshold" ? Number(dlg.querySelector("#rule-threshold").value) : 0,
        severity: dlg.querySelector("#rule-severity").value,
        for_seconds: Number(dlg.querySelector("#rule-for").value) || 0,
        hysteresis: type === "metric_threshold" ? (Number(dlg.querySelector("#rule-hysteresis").value) || 0) : 0,
        keep_firing_for_seconds: Number(dlg.querySelector("#rule-keep-firing")?.value) || 0,
        repeat_interval_seconds: Math.max(1, Number(dlg.querySelector("#rule-repeat").value) || 14400),
        enabled: enabledSw.getAttribute("aria-checked") === "true"
      };
      if (!payload.name) {
        errEl.textContent = t("rules.err_name");
        dlg.querySelector("#rule-name")?.focus();
        return;
      }
      saveBtn.disabled = true;
      saveBtn.textContent = t("common.saving");
      try {
        if (isEdit) {
          await api.updateRule(rule.id, payload);
        } else {
          await api.createRule(payload);
        }
        showToast(t("rules.saved"), "success");
        closeDialog();
        onDone?.();
      } catch (err) {
        errEl.textContent = err instanceof ApiError && err.status === 409
          ? t("rules.err_duplicate")
          : err.message || t("common.unknown_error");
      } finally {
        saveBtn.disabled = false;
        saveBtn.textContent = t("common.save");
      }
    });
  });
}

export async function openEnrollDialog({ onDone } = {}) {
  let countdownTimer = null;
  const clearTimer = () => {
    if (countdownTimer) {
      clearInterval(countdownTimer);
      countdownTimer = null;
    }
  };

  const renderLoading = () => {
    showDialogHtml(`
      <div class="dialog-head">
        <h2 class="dialog-title">${esc(t("enroll.title"))}</h2>
        <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
      </div>
      <div class="dialog-body">
        <div class="skeleton" style="height:220px"></div>
      </div>
      <div class="dialog-foot">
        <button type="button" class="btn btn-secondary" data-dlg-close>${esc(t("common.close"))}</button>
      </div>
    `);
  };

  const generate = async () => {
    clearTimer();
    renderLoading();
    // If the operator closes the dialog while the request is in
    // flight, do not pop it back open when the code arrives.
    let cancelled = false;
    const dlgEl = dialogEl();
    const onClose = () => { cancelled = true; };
    dlgEl?.addEventListener("close", onClose, { once: true });
    try {
      const data = await api.createEnrollment();
      dlgEl?.removeEventListener("close", onClose);
      if (cancelled) return;
      const origin = window.location.origin;
      const qrPayload = JSON.stringify({ server: origin, code: data.code });
      let qrSvg = "";
      try {
        qrSvg = renderQrSvg(qrPayload, 172, t("enroll.qr_label"));
      } catch (_) {
        qrSvg = "";
      }

      const linuxCmd = `COREVIEW_ENROLL_CODE='${data.code}' coreview-agent enroll -server ${origin}`;
      const winCmd = `$env:COREVIEW_ENROLL_CODE='${data.code}'; .\\coreview-agent.exe enroll -server ${origin}`;
      let activeOs = "linux";

      showDialogHtml(`
        <div class="dialog-head">
          <h2 class="dialog-title">${esc(t("enroll.title"))}</h2>
          <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
        </div>
        <div class="dialog-body">
          <p style="font-size:13px;color:var(--text-secondary)">${esc(t("enroll.desc"))}</p>

          ${qrSvg ? `
            <div class="qr-wrap">
              <div class="qr-plate">${qrSvg}</div>
              <span class="field-hint">${esc(t("enroll.qr_caption"))}</span>
            </div>
          ` : ""}

          <div class="field">
            <div style="display:flex;align-items:center;justify-content:space-between;gap:8px">
              <span class="field-label">${esc(t("enroll.code_label"))}</span>
              <span class="pill tabular" id="enroll-countdown"></span>
            </div>
            <div class="code-box">
              <code id="enroll-code-val" translate="no">${esc(data.code)}</code>
              <button type="button" class="btn btn-ghost btn-icon" id="copy-enroll-code" title="${esc(t("common.copy"))}" aria-label="${esc(t("common.copy"))}">${icon("copy", "icon-sm")}</button>
            </div>
            <span class="field-hint">${esc(t("enroll.regen_note"))}</span>
          </div>

          <div class="field">
            <div style="display:flex;align-items:center;justify-content:space-between;gap:8px">
              <div class="segmented" role="group">
                <button type="button" class="segmented-btn is-active" data-os-cmd="linux">${esc(t("enroll.linux_tab"))}</button>
                <button type="button" class="segmented-btn" data-os-cmd="windows">${esc(t("enroll.windows_tab"))}</button>
              </div>
              <button type="button" class="btn btn-secondary btn-sm" id="copy-enroll-cmd">
                ${icon("copy", "icon-sm")}
                <span>${esc(t("common.copy"))}</span>
              </button>
            </div>
            <div class="code-box"><code id="enroll-cmd-code" translate="no">${esc(linuxCmd)}</code></div>
          </div>
        </div>
        <div class="dialog-foot">
          <button type="button" class="btn btn-secondary" id="enroll-regen-btn">${esc(t("enroll.regenerate"))}</button>
          <button type="button" class="btn btn-primary" data-dlg-close>${esc(t("common.close"))}</button>
        </div>
      `, (dlg) => {
        dlg.addEventListener("close", clearTimer, { once: true });

        const cdEl = dlg.querySelector("#enroll-countdown");
        const updateCountdown = () => {
          const rem = Math.floor((Date.parse(data.expires_at) - Date.now()) / 1000);
          if (rem <= 0) {
            cdEl.textContent = t("enroll.expired");
            cdEl.className = "pill pill-unresponsive";
            clearTimer();
            dlg.querySelector("#copy-enroll-code")?.setAttribute("disabled", "");
            dlg.querySelector("#copy-enroll-cmd")?.setAttribute("disabled", "");
          } else {
            cdEl.textContent = t("enroll.expires", { time: formatDurationSeconds(rem) });
          }
        };
        updateCountdown();
        countdownTimer = setInterval(updateCountdown, 1000);

        const cmdCode = dlg.querySelector("#enroll-cmd-code");
        dlg.querySelectorAll("[data-os-cmd]").forEach((btn) => {
          btn.addEventListener("click", () => {
            activeOs = btn.dataset.osCmd;
            dlg.querySelectorAll("[data-os-cmd]").forEach((b) => b.classList.toggle("is-active", b === btn));
            cmdCode.textContent = activeOs === "linux" ? linuxCmd : winCmd;
          });
        });

        dlg.querySelector("#copy-enroll-code")?.addEventListener("click", async () => {
          if (await copyText(data.code)) showToast(t("overview.copied"), "success");
          else showToast(t("common.copy_failed"));
        });

        dlg.querySelector("#copy-enroll-cmd")?.addEventListener("click", async () => {
          if (await copyText(activeOs === "linux" ? linuxCmd : winCmd)) showToast(t("overview.copied"), "success");
          else showToast(t("common.copy_failed"));
        });

        dlg.querySelector("#enroll-regen-btn")?.addEventListener("click", generate);
        onDone?.();
      });
    } catch (err) {
      dlgEl?.removeEventListener("close", onClose);
      if (cancelled) return;
      showDialogHtml(`
        <div class="dialog-head">
          <h2 class="dialog-title">${esc(t("enroll.title"))}</h2>
          <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
        </div>
        <div class="dialog-body"><p class="field-error">${esc(err.message || t("common.unknown_error"))}</p></div>
        <div class="dialog-foot"><button type="button" class="btn btn-primary" data-dlg-close>${esc(t("common.close"))}</button></div>
      `);
    }
  };

  await generate();
}

export function openAddWidgetDialog({ widgetsData, onAdd }) {
  const layout = widgetsData?.layout || [];
  const activeIds = new Set(layout.map((w) => w.id));
  const catalog = widgetsData?.catalog || [];
  const catalogMap = new Map(catalog.map((c) => [c.id, c]));
  const available = catalog.filter((c) => !activeIds.has(c.id));
  const builtins = available.filter((c) => c.kind === "builtin");
  const extensions = available.filter((c) => c.kind === "extension");

  const renderGroup = (title, items) => {
    if (!items.length) return "";
    return `
      <div class="widget-subblock">
        <div class="widget-sublabel">${esc(title)}</div>
        <div class="adw-group">
          ${items.map((item) => `
            <button type="button" class="adw-row adw-row-interactive" data-add-widget-id="${esc(item.id)}">
              <div class="adw-row-main">
                <div class="adw-row-title">
                  ${icon(item.kind === "extension" ? "puzzle" : "cpu", "icon-sm")}
                  <span translate="no">${esc(widgetTitle(item.id, catalogMap))}</span>
                  ${item.extension?.version ? `<span class="pill tabular">v${esc(item.extension.version)}</span>` : ""}
                  ${!item.available ? `<span class="pill pill-warning">${esc(t("widgets.unavailable"))}</span>` : ""}
                </div>
                ${widgetDescription(item) ? `<div class="adw-row-desc">${esc(widgetDescription(item))}</div>` : ""}
              </div>
              <div class="adw-row-end">
                <span class="pill tabular">${item.default_width === 2 ? "2x" : "1x"}</span>
                ${icon("plus", "icon-sm")}
              </div>
            </button>
          `).join("")}
        </div>
      </div>
    `;
  };

  showDialogHtml(`
    <div class="dialog-head">
      <h2 class="dialog-title">${esc(t("widgets.add_title"))}</h2>
      <button type="button" class="btn btn-ghost btn-icon" data-dlg-close aria-label="${esc(t("common.close"))}">${icon("x", "icon-sm")}</button>
    </div>
    <div class="dialog-body">
      <p class="section-subtitle">${esc(t("widgets.add_desc"))}</p>
      ${available.length === 0 ? `
        <div class="panel panel-pad"><span class="section-subtitle">${esc(t("widgets.all_added"))}</span></div>
      ` : `
        ${renderGroup(t("widgets.add_builtin"), builtins)}
        ${renderGroup(t("widgets.add_extensions"), extensions)}
      `}
    </div>
    <div class="dialog-foot">
      <button type="button" class="btn btn-secondary" data-dlg-close>${esc(t("common.close"))}</button>
    </div>
  `, (dlg) => {
    dlg.querySelectorAll("[data-add-widget-id]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const item = catalogMap.get(btn.dataset.addWidgetId);
        if (!item) return;
        btn.disabled = true;
        closeDialog();
        await onAdd?.(item);
      });
    });
  });
}
