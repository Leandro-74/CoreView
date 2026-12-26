import { api, ApiError } from "../api.js";
import { openConfirmDialog, openEnrollDialog } from "../components/modals.js";
import { showToast } from "../components/toast.js";
import { esc, formatRelative } from "../format.js";
import { getLang, safeT, setLang, t } from "../i18n.js";
import { deviceClassIcon, icon } from "../icons.js";
import { bindPasswordMeter, checkPasswordPolicy, passwordErrorKey } from "../password.js";
import { getIntervalSeconds, refreshData, routeHref, setServerInterval, store } from "../state.js";

const TABS = [
  { id: "appearance", icon: "sun" },
  { id: "collection", icon: "activity" },
  { id: "notifications", icon: "send" },
  { id: "reports", icon: "clock" },
  { id: "devices", icon: "server" },
  { id: "account", icon: "shield" }
];

const WEEKDAYS_EN = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];
const WEEKDAYS_PT = ["Segunda", "Terça", "Quarta", "Quinta", "Sexta", "Sábado", "Domingo"];

let mountedTab = "";
let mountedLang = "";
let mountedUser = "";
let mountedHadData = false;

function renderAppearance(pane, ctx) {
  const prefs = window.CoreViewTheme.getPrefs();
  // Validate before interpolating into style/value contexts: the
  // stored preference is localStorage data, not trusted markup.
  const customAccent = /^#[0-9a-fA-F]{6}$/.test(prefs.accentCustom || "")
    ? prefs.accentCustom
    : "#4b6fa5";
  const presets = window.CoreViewTheme.PRESETS;
  const resolved = document.documentElement.getAttribute("data-theme") || "light";
  const lang = getLang();

  pane.innerHTML = `
    <div class="adw-group">
      <div class="adw-row">
        <div class="adw-row-main">
          <div class="adw-row-title">${esc(t("appearance.theme"))}</div>
          <div class="adw-row-desc">${esc(t("appearance.theme_desc"))}</div>
        </div>
        <div class="adw-row-end">
          <div class="segmented" role="group">
            ${["light", "dark", "system"].map((mode) => `
              <button type="button" class="segmented-btn ${prefs.theme === mode ? "is-active" : ""}" data-theme-mode="${mode}">
                ${esc(t(`appearance.${mode}`))}
              </button>
            `).join("")}
          </div>
        </div>
      </div>

      <div class="adw-row" style="flex-wrap:wrap">
        <div class="adw-row-main">
          <div class="adw-row-title">${esc(t("appearance.accent"))}</div>
          <div class="adw-row-desc">${esc(t("appearance.accent_desc"))}</div>
        </div>
        <div class="adw-row-end">
          <div class="swatch-grid">
            ${Object.entries(presets).map(([key, info]) => {
              const color = info[resolved];
              const active = prefs.accent === key;
              return `
                <button type="button" class="swatch-btn ${active ? "is-active" : ""}" data-accent-key="${key}" title="${esc(info.label)}" aria-label="${esc(info.label)}" aria-pressed="${active ? "true" : "false"}" style="background:${color}">
                  ${active ? icon("check", "icon-sm") : ""}
                </button>
              `;
            }).join("")}
            <label class="swatch-btn ${prefs.accent === "custom" ? "is-active" : ""}" title="${esc(t("appearance.custom"))}" style="background:${customAccent};position:relative;overflow:hidden">
              <input type="color" id="custom-accent-input" aria-label="${esc(t("appearance.custom"))}" value="${customAccent}" style="opacity:0;position:absolute;inset:0;width:100%;height:100%;cursor:pointer">
              ${prefs.accent === "custom" ? icon("check", "icon-sm") : ""}
            </label>
          </div>
        </div>
      </div>

      <div class="adw-row">
        <div class="adw-row-main">
          <div class="adw-row-title">${esc(t("appearance.language"))}</div>
          <div class="adw-row-desc">${esc(t("appearance.language_desc"))}</div>
        </div>
        <div class="adw-row-end">
          <div class="segmented" role="group">
            <button type="button" class="segmented-btn ${lang === "en" ? "is-active" : ""}" data-set-lang="en">English</button>
            <button type="button" class="segmented-btn ${lang === "pt-BR" ? "is-active" : ""}" data-set-lang="pt-BR">Português (BR)</button>
          </div>
        </div>
      </div>
    </div>
  `;

  pane.querySelectorAll("[data-theme-mode]").forEach((btn) => {
    btn.addEventListener("click", () => {
      window.CoreViewTheme.apply({ ...window.CoreViewTheme.getPrefs(), theme: btn.dataset.themeMode });
      renderAppearance(pane, ctx);
    });
  });

  pane.querySelectorAll("[data-accent-key]").forEach((btn) => {
    btn.addEventListener("click", () => {
      window.CoreViewTheme.apply({ ...window.CoreViewTheme.getPrefs(), accent: btn.dataset.accentKey });
      renderAppearance(pane, ctx);
    });
  });

  pane.querySelector("#custom-accent-input")?.addEventListener("input", (e) => {
    window.CoreViewTheme.apply({ ...window.CoreViewTheme.getPrefs(), accent: "custom", accentCustom: e.target.value });
  });
  pane.querySelector("#custom-accent-input")?.addEventListener("change", () => {
    renderAppearance(pane, ctx);
  });

  pane.querySelectorAll("[data-set-lang]").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLang(btn.dataset.setLang);
      mountedTab = "";
      ctx.onShellRefresh?.();
    });
  });
}

function renderCollection(pane) {
  const interval = getIntervalSeconds();
  const presets = [1, 5, 15, 30, 60];

  pane.innerHTML = `
    <div class="adw-group">
      <div class="adw-row" style="flex-direction:column;align-items:stretch;gap:12px">
        <div class="adw-row-main">
          <div class="adw-row-title">${esc(t("collection.interval"))}</div>
          <div class="adw-row-desc">${esc(t("collection.interval_desc"))}</div>
        </div>
        <div class="adw-row-end" style="flex-wrap:wrap;justify-content:space-between">
          <div class="segmented" role="group" aria-label="${esc(t("collection.interval"))}">
            ${presets.map((p) => `<button type="button" class="segmented-btn ${interval === p ? "is-active" : ""}" data-int-preset="${p}">${p}s</button>`).join("")}
          </div>
          <form id="interval-form" style="display:flex;align-items:center;gap:8px">
            <label class="field-label" for="interval-input" style="position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)">${esc(t("collection.interval"))}</label>
            <input class="input input-sm tabular" id="interval-input" name="report_interval_seconds" type="number" inputmode="numeric" min="1" max="3600" value="${interval}" style="width:86px">
            <button type="submit" class="btn btn-primary btn-sm" id="interval-save-btn">${esc(t("common.save"))}</button>
          </form>
        </div>
      </div>
    </div>
  `;

  const input = pane.querySelector("#interval-input");
  const saveBtn = pane.querySelector("#interval-save-btn");

  pane.querySelectorAll("[data-int-preset]").forEach((btn) => {
    btn.addEventListener("click", () => {
      input.value = btn.dataset.intPreset;
      pane.querySelectorAll("[data-int-preset]").forEach((b) => b.classList.toggle("is-active", b === btn));
    });
  });

  pane.querySelector("#interval-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const val = Math.max(1, Math.min(3600, Math.round(Number(input.value) || 1)));
    input.value = String(val);
    saveBtn.disabled = true;
    saveBtn.dataset.busy = "true";
    saveBtn.textContent = t("common.saving");
    try {
      const updated = await api.putSettings(val);
      setServerInterval(updated.report_interval_seconds);
      showToast(t("collection.saved"), "success");
      renderCollection(pane);
    } catch (err) {
      showToast(err.message || t("common.unknown_error"), "error");
      saveBtn.disabled = false;
      saveBtn.textContent = t("common.save");
    } finally {
      delete saveBtn.dataset.busy;
    }
  });
}

function renderNotifications(pane) {
  const channels = store.channels || [];
  pane.innerHTML = `
    <div class="section-header">
      <div>
        <h2 class="section-title">${esc(t("notify.title"))}</h2>
        <p class="section-subtitle">${esc(t("notify.desc"))}</p>
      </div>
    </div>

    ${channels.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("send", "icon-lg")}</div>
        <h3 class="empty-title">${esc(t("notify.empty_title"))}</h3>
        <p class="empty-desc">${esc(t("notify.empty_desc"))}</p>
      </div>
    ` : `
      <div class="adw-group">
        ${channels.map((ch) => {
          const dot = ch.last_error ? "unresponsive" : ch.last_success_at ? "online" : "unknown_never_seen";
          const desc = ch.last_error
            ? ch.last_error
            : ch.last_success_at
              ? t("notify.last_success", { ago: formatRelative(ch.last_success_at) })
              : t("notify.never_tested");
          return `
            <div class="adw-row">
              <div class="adw-row-main">
                <div class="adw-row-title">
                  <span class="status-dot ${dot}"></span>
                  <span style="text-transform:capitalize">${esc(ch.type)}</span>
                </div>
                <div class="adw-row-desc">${esc(desc)}</div>
              </div>
              <div class="adw-row-end">
                <button type="button" class="btn btn-secondary btn-sm" data-test-ch="${esc(ch.type)}">${esc(t("notify.test"))}</button>
              </div>
            </div>
          `;
        }).join("")}
      </div>
    `}
  `;

  pane.querySelectorAll("[data-test-ch]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const typ = btn.dataset.testCh;
      btn.disabled = true;
      btn.dataset.busy = "true";
      try {
        await api.testNotifyChannel(typ);
        showToast(t("notify.test_ok", { type: typ }), "success");
      } catch (err) {
        showToast(err.message || t("common.unknown_error"), "error");
      } finally {
        delete btn.dataset.busy;
        try {
          store.channels = (await api.listNotifyChannels()) || [];
        } catch (_) {
          // Keep the last known channel health if the refresh fails;
          // the pane re-render below re-enables the test button.
        }
        renderNotifications(pane);
      }
    });
  });
}

function renderReports(pane) {
  const rs = store.reportSettings || {
    enabled: false,
    timezone: "UTC",
    daily_hour: 8,
    weekly_weekday: 1,
    weekly_hour: 9
  };
  const weekdays = getLang() === "pt-BR" ? WEEKDAYS_PT : WEEKDAYS_EN;
  const hourOpts = (sel) => Array.from({ length: 24 }, (_, h) =>
    `<option value="${h}" ${sel === h ? "selected" : ""}>${String(h).padStart(2, "0")}:00</option>`
  ).join("");

  pane.innerHTML = `
    <div class="section-header">
      <div>
        <h2 class="section-title">${esc(t("reports.title"))}</h2>
        <p class="section-subtitle">${esc(t("reports.desc"))}</p>
      </div>
    </div>

    <form id="reports-form" class="panel panel-pad" style="display:flex;flex-direction:column;gap:14px">
      <div class="adw-row" style="padding:0 0 12px;border-bottom:1px solid var(--divider)">
        <span id="rep-enabled-label" style="font-weight:500">${esc(t("reports.enabled"))}</span>
        <button type="button" class="switch" id="rep-enabled" role="switch" aria-labelledby="rep-enabled-label" aria-checked="${rs.enabled ? "true" : "false"}"></button>
      </div>

      <div class="field">
        <label class="field-label" for="rep-tz">${esc(t("reports.timezone"))}</label>
        <div style="display:flex;gap:8px;flex-wrap:wrap">
          <input class="input" id="rep-tz" name="timezone" type="text" autocomplete="off" spellcheck="false" value="${esc(rs.timezone)}" style="flex:1;min-width:180px" required>
          <button type="button" class="btn btn-secondary btn-sm" id="rep-browser-tz">${esc(t("reports.use_browser_tz"))}</button>
        </div>
      </div>

      <div class="form-grid-2">
        <div class="field">
          <label class="field-label" for="rep-daily-hr">${esc(t("reports.daily_hour"))}</label>
          <select class="select tabular" id="rep-daily-hr" name="daily_hour">${hourOpts(rs.daily_hour)}</select>
        </div>
        <div class="field">
          <label class="field-label" for="rep-weekly-day">${esc(t("reports.weekly_day"))}</label>
          <select class="select" id="rep-weekly-day" name="weekly_weekday">
            ${weekdays.map((name, i) => `<option value="${i + 1}" ${rs.weekly_weekday === i + 1 ? "selected" : ""}>${esc(name)}</option>`).join("")}
          </select>
        </div>
      </div>

      <div class="field" style="max-width:240px">
        <label class="field-label" for="rep-weekly-hr">${esc(t("reports.weekly_hour"))}</label>
        <select class="select tabular" id="rep-weekly-hr" name="weekly_hour">${hourOpts(rs.weekly_hour)}</select>
      </div>

      <div class="field-error" id="rep-err" role="alert" aria-live="polite"></div>
      <div>
        <button type="submit" class="btn btn-primary" id="rep-save-btn">${esc(t("common.save"))}</button>
      </div>
    </form>
  `;

  const sw = pane.querySelector("#rep-enabled");
  sw?.addEventListener("click", () => {
    sw.setAttribute("aria-checked", String(sw.getAttribute("aria-checked") !== "true"));
  });

  pane.querySelector("#rep-browser-tz")?.addEventListener("click", () => {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (tz) pane.querySelector("#rep-tz").value = tz;
  });

  pane.querySelector("#reports-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = pane.querySelector("#rep-err");
    const saveBtn = pane.querySelector("#rep-save-btn");
    errEl.textContent = "";
    saveBtn.disabled = true;
    saveBtn.dataset.busy = "true";
    try {
      const updated = await api.putReportSettings({
        enabled: sw.getAttribute("aria-checked") === "true",
        timezone: pane.querySelector("#rep-tz").value.trim(),
        daily_hour: Number(pane.querySelector("#rep-daily-hr").value),
        weekly_weekday: Number(pane.querySelector("#rep-weekly-day").value),
        weekly_hour: Number(pane.querySelector("#rep-weekly-hr").value)
      });
      store.reportSettings = updated;
      showToast(t("reports.saved"), "success");
    } catch (err) {
      errEl.textContent = err.message || t("common.unknown_error");
    } finally {
      delete saveBtn.dataset.busy;
      saveBtn.disabled = false;
    }
  });
}

function renderDevices(pane) {
  const devices = store.devices || [];
  pane.innerHTML = `
    <div class="section-header">
      <div>
        <h2 class="section-title">${esc(t("devices.manage_title"))}</h2>
        <p class="section-subtitle">${esc(t("devices.manage_desc"))}</p>
      </div>
      <button type="button" class="btn btn-primary btn-sm" id="settings-add-dev">
        ${icon("plus", "icon-sm")}
        <span>${esc(t("device.add"))}</span>
      </button>
    </div>

    ${devices.length === 0 ? `
      <div class="panel empty-state">
        <div class="empty-icon">${icon("server", "icon-lg")}</div>
        <h3 class="empty-title">${esc(t("overview.empty_title"))}</h3>
        <p class="empty-desc">${esc(t("overview.empty_desc"))}</p>
      </div>
    ` : `
      <div class="adw-group">
        ${devices.map((d) => {
          const retired = d.contact_state === "retired" || Boolean(d.revoked_at);
          const classes = ["notebook_desktop", "server", "android_economical", "android_fgs"];
          return `
            <div class="adw-row">
              <div class="adw-row-main">
                <div class="adw-row-title">
                  <span class="status-dot ${esc(d.contact_state)}"></span>
                  <span translate="no">${esc(d.name)}</span>
                  <span class="pill">${icon(deviceClassIcon(d.device_class), "icon-sm")}<span>${esc(safeT(`device.class.${d.device_class}`, d.device_class))}</span></span>
                </div>
                <div class="adw-row-desc mono" translate="no">${esc(d.fingerprint.slice(0, 16))}… · ${d.last_seen_at ? esc(formatRelative(d.last_seen_at)) : esc(t("overview.never_reported"))}</div>
              </div>
              <div class="adw-row-end">
                <select class="select" data-class-id="${esc(d.id)}" aria-label="${esc(t("devices.class_label"))}" ${retired ? "disabled" : ""} style="width:auto;min-width:150px">
                  ${classes.map((cls) => `<option value="${cls}" ${d.device_class === cls ? "selected" : ""}>${esc(safeT(`device.class.${cls}`, cls))}</option>`).join("")}
                </select>
                <span class="pill">${esc(safeT(`state.${d.contact_state}`, d.contact_state))}</span>
                <button type="button" class="btn btn-danger btn-sm" data-revoke-id="${esc(d.id)}" ${retired ? "disabled" : ""}>
                  ${esc(t("devices.revoke"))}
                </button>
              </div>
            </div>
          `;
        }).join("")}
      </div>
    `}
  `;

  pane.querySelector("#settings-add-dev")?.addEventListener("click", () => {
    openEnrollDialog({ onDone: () => refreshData(true) });
  });

  pane.querySelectorAll("[data-class-id]").forEach((sel) => {
    sel.addEventListener("change", async () => {
      const dev = devices.find((x) => x.id === sel.dataset.classId);
      if (!dev) return;
      const prev = dev.device_class;
      const next = sel.value;
      sel.disabled = true;
      sel.dataset.busy = "true";
      try {
        await api.setDeviceClass(dev.id, next);
        showToast(t("devices.class_saved"), "success");
        await refreshData(true);
        renderDevices(pane);
      } catch (err) {
        sel.value = prev;
        showToast(err.message || t("common.unknown_error"), "error");
      } finally {
        delete sel.dataset.busy;
        sel.disabled = false;
      }
    });
  });

  pane.querySelectorAll("[data-revoke-id]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const dev = devices.find((x) => x.id === btn.dataset.revokeId);
      if (!dev) return;
      openConfirmDialog({
        title: t("devices.revoke_title"),
        body: t("devices.revoke_desc", { name: dev.name }),
        confirmLabel: t("devices.revoke"),
        danger: true,
        onConfirm: async () => {
          await api.revokeDevice(dev.id);
          showToast(t("devices.revoked_ok"), "success");
          await refreshData(true);
          renderDevices(pane);
        }
      });
    });
  });
}

function renderAccount(pane) {
  const user = store.user || { username: "", via: "session" };
  const isSession = user.via === "session";

  pane.innerHTML = `
    <div class="adw-group">
      <div class="adw-row">
        <div class="adw-row-main">
          <div class="adw-row-title">${esc(t("account.signed_in_as"))}: <strong>${esc(user.username)}</strong></div>
          <div class="adw-row-desc">${esc(isSession ? t("account.auth_via_session") : t("account.auth_via_bearer"))}</div>
        </div>
        <div class="adw-row-end">
          <button type="button" class="btn btn-secondary btn-sm" id="account-logout-btn">
            ${icon("logout", "icon-sm")}
            <span>${esc(t("auth.logout"))}</span>
          </button>
        </div>
      </div>
    </div>

    <form id="pw-form" class="panel panel-pad" style="display:flex;flex-direction:column;gap:14px">
      <h2 class="section-title">${esc(t("account.password_title"))}</h2>
      ${isSession ? "" : `<p class="field-hint">${esc(t("account.bearer_note"))}</p>`}

      <div class="field">
        <label class="field-label" for="pw-cur">${esc(t("account.current_pw"))}</label>
        <input class="input" id="pw-cur" name="current_password" type="password" autocomplete="current-password" ${isSession ? "required" : "disabled"}>
      </div>
      <div class="form-grid-2">
        <div class="field">
          <label class="field-label" for="pw-new">${esc(t("account.new_pw"))}</label>
          <input class="input" id="pw-new" name="new_password" type="password" autocomplete="new-password" ${isSession ? "required" : "disabled"}>
          ${isSession ? `
            <div class="pw-meter" aria-hidden="true"><div class="pw-meter-fill" id="pw-new-fill"></div></div>
            <div class="pw-rules" id="pw-new-rules" aria-live="polite"></div>
          ` : ""}
        </div>
        <div class="field">
          <label class="field-label" for="pw-conf">${esc(t("account.confirm_pw"))}</label>
          <input class="input" id="pw-conf" name="confirm_password" type="password" autocomplete="new-password" ${isSession ? "required" : "disabled"}>
        </div>
      </div>
      <div class="field-error" id="pw-err" role="alert" aria-live="polite"></div>
      <div>
        <button type="submit" class="btn btn-primary" id="pw-save-btn" ${isSession ? "" : "disabled"}>${esc(t("account.change_pw"))}</button>
      </div>
    </form>
  `;

  pane.querySelector("#account-logout-btn")?.addEventListener("click", () => {
    document.getElementById("logout-btn")?.click();
  });

  const newPwInput = pane.querySelector("#pw-new");
  const resetMeter = bindPasswordMeter(
    newPwInput,
    pane.querySelector("#pw-new-fill"),
    pane.querySelector("#pw-new-rules")
  );

  pane.querySelector("#pw-form")?.addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = pane.querySelector("#pw-err");
    const btn = pane.querySelector("#pw-save-btn");
    const newInput = pane.querySelector("#pw-new");
    const confInput = pane.querySelector("#pw-conf");
    errEl.textContent = "";
    const cur = pane.querySelector("#pw-cur").value;
    const nw = newInput.value;
    const cf = confInput.value;
    const pwRes = checkPasswordPolicy(nw);
    if (!pwRes.ok) {
      errEl.textContent = t(passwordErrorKey(pwRes));
      newInput.focus();
      return;
    }
    if (nw !== cf) {
      errEl.textContent = t("auth.err_password_match");
      confInput.focus();
      return;
    }
    btn.disabled = true;
    btn.textContent = t("common.saving");
    try {
      await api.changePassword(cur, nw);
      showToast(t("account.pw_updated"), "success");
      pane.querySelector("#pw-form").reset();
      resetMeter();
    } catch (err) {
      errEl.textContent = err instanceof ApiError && err.status === 401
        ? t("account.err_current_pw")
        : err.message || t("common.unknown_error");
      if (err instanceof ApiError && err.status === 400) {
        newInput.focus();
      } else {
        pane.querySelector("#pw-cur")?.focus();
      }
    } finally {
      btn.disabled = false;
      btn.textContent = t("account.change_pw");
    }
  });
}

export function render(container, ctx) {
  const tab = store.settingsTab || "appearance";
  const lang = getLang();
  const uname = store.user?.username || "";
  const hasData = Boolean(store.settings && store.reportSettings);

  // Preserve active form inputs across background 5s polling ticks,
  // while still hydrating once initial server settings arrive.
  if (
    !ctx.routeChanged &&
    mountedTab === tab &&
    mountedLang === lang &&
    mountedUser === uname &&
    (mountedHadData || !hasData) &&
    container.querySelector(".settings-layout")
  ) {
    const pane = container.querySelector("#settings-pane");
    if (pane && tab === "devices") {
      renderDevices(pane);
    } else if (pane && tab === "notifications") {
      renderNotifications(pane);
    }
    return;
  }

  mountedTab = tab;
  mountedLang = lang;
  mountedUser = uname;
  mountedHadData = hasData;

  container.innerHTML = `
    <div class="page-head">
      <div>
        <h1 class="page-title">${esc(t("settings.title"))}</h1>
        <p class="page-subtitle">${esc(t("settings.sub"))}</p>
      </div>
    </div>

    <div class="settings-layout">
      <nav class="settings-nav" aria-label="${esc(t("settings.sections_label"))}">
        ${TABS.map((item) => {
          const active = tab === item.id;
          return `
          <a href="${esc(routeHref("settings", { tab: item.id }))}" class="nav-item ${active ? "is-active" : ""}" data-stab="${item.id}" ${active ? 'aria-current="page"' : ""}>
            <span class="nav-item-left">
              ${icon(item.icon, "icon-sm")}
              <span>${esc(t(`settings.tab.${item.id}`))}</span>
            </span>
          </a>
          `;
        }).join("")}
      </nav>
      <div class="settings-pane" id="settings-pane"></div>
    </div>
  `;

  const pane = container.querySelector("#settings-pane");
  if (tab === "appearance") renderAppearance(pane, ctx);
  else if (tab === "collection") renderCollection(pane);
  else if (tab === "notifications") renderNotifications(pane);
  else if (tab === "reports") renderReports(pane);
  else if (tab === "devices") renderDevices(pane);
  else if (tab === "account") renderAccount(pane);
}
