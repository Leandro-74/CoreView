import { api, ApiError } from "../api.js";
import { esc } from "../format.js";
import { getLang, setLang, t } from "../i18n.js";
import { icon } from "../icons.js";
import { bindPasswordMeter, checkPasswordPolicy, passwordErrorKey } from "../password.js";

const USERNAME_RE = /^[a-z0-9_.\-]{3,64}$/;

export function renderAuthView(container, { setupRequired, onAuthenticated }) {
  const prefs = window.CoreViewTheme.getPrefs();
  const lang = getLang();

  const themeIcon = prefs.theme === "dark" ? "moon" : prefs.theme === "light" ? "sun" : "monitor";
  const themeLabel = t(`appearance.${prefs.theme}`);

  container.innerHTML = `
    <div class="auth-page">
      <div class="auth-topbar">
        <div class="brand-lockup" translate="no">
          <span class="brand-mark brand-mark-sm">${icon("brand")}</span>
          <span>CoreView</span>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-secondary btn-sm" id="auth-theme-btn" aria-label="${esc(t("appearance.theme"))}" title="${esc(t("appearance.theme"))}">
            ${icon(themeIcon, "icon-sm")}
            <span>${esc(themeLabel)}</span>
          </button>
          <div class="segmented" role="group" aria-label="${esc(t("appearance.language"))}">
            <button type="button" class="segmented-btn ${lang === "en" ? "is-active" : ""}" data-auth-lang="en">EN</button>
            <button type="button" class="segmented-btn ${lang === "pt-BR" ? "is-active" : ""}" data-auth-lang="pt-BR">PT-BR</button>
          </div>
        </div>
      </div>

      <div class="auth-center">
        <div class="panel auth-card">
          <div class="auth-brand">
            <span class="brand-mark">${icon("brand")}</span>
            <div>
              <h1 class="auth-title">${esc(setupRequired ? t("auth.setup_title") : t("auth.login_title"))}</h1>
              <p class="auth-sub">${esc(setupRequired ? t("auth.setup_sub") : t("auth.login_sub"))}</p>
            </div>
          </div>

          <form class="auth-form" id="auth-form" novalidate>
            <div class="field">
              <label class="field-label" for="auth-username">${esc(t("auth.username"))}</label>
              <input class="input" id="auth-username" name="username" type="text" autocomplete="username" autocapitalize="none" spellcheck="false" required>
              ${setupRequired ? `<span class="field-hint">${esc(t("auth.username_hint"))}</span>` : ""}
            </div>

            <div class="field">
              <label class="field-label" for="auth-password">${esc(t("auth.password"))}</label>
              <input class="input" id="auth-password" name="password" type="password" autocomplete="${setupRequired ? "new-password" : "current-password"}" required>
              ${setupRequired ? `
                <div class="pw-meter" aria-hidden="true"><div class="pw-meter-fill" id="auth-pw-fill"></div></div>
                <div class="pw-rules" id="auth-pw-rules" aria-live="polite"></div>
              ` : ""}
            </div>

            ${setupRequired ? `
              <div class="field">
                <label class="field-label" for="auth-confirm">${esc(t("auth.confirm_password"))}</label>
                <input class="input" id="auth-confirm" name="confirm" type="password" autocomplete="new-password" required>
              </div>
              <div class="field">
                <label class="field-label" for="auth-admin-token">${esc(t("auth.admin_token"))}</label>
                <input class="input" id="auth-admin-token" name="admin_token" type="password" autocomplete="off" spellcheck="false" required>
                <span class="field-hint">${esc(t("auth.admin_token_hint"))}</span>
              </div>
            ` : ""}

            <div class="field-error" id="auth-error" role="alert" aria-live="polite"></div>

            <button type="submit" class="btn btn-primary" id="auth-submit">
              ${esc(setupRequired ? t("auth.setup_submit") : t("auth.login_submit"))}
            </button>
          </form>
        </div>
      </div>
    </div>
  `;

  // Theme/language toggles re-render the form; carry the typed
  // credentials (and focus) across so nothing is lost.
  const rerenderPreserving = (focusSelector) => {
    const u = container.querySelector("#auth-username")?.value || "";
    const p = container.querySelector("#auth-password")?.value || "";
    const c = container.querySelector("#auth-confirm")?.value || "";
    const tok = container.querySelector("#auth-admin-token")?.value || "";
    renderAuthView(container, { setupRequired, onAuthenticated });
    const nu = container.querySelector("#auth-username");
    if (nu) nu.value = u;
    const np = container.querySelector("#auth-password");
    if (np && p) {
      np.value = p;
      np.dispatchEvent(new Event("input", { bubbles: true }));
    }
    const nc = container.querySelector("#auth-confirm");
    if (nc) nc.value = c;
    const nt = container.querySelector("#auth-admin-token");
    if (nt) nt.value = tok;
    if (focusSelector) container.querySelector(focusSelector)?.focus();
  };

  container.querySelector("#auth-theme-btn")?.addEventListener("click", () => {
    const order = ["system", "light", "dark"];
    const cur = window.CoreViewTheme.getPrefs();
    const next = order[(order.indexOf(cur.theme) + 1) % order.length];
    window.CoreViewTheme.apply({ ...cur, theme: next });
    rerenderPreserving("#auth-theme-btn");
  });

  container.querySelectorAll("[data-auth-lang]").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLang(btn.dataset.authLang);
      rerenderPreserving(`[data-auth-lang="${btn.dataset.authLang}"]`);
    });
  });

  const pwInput = container.querySelector("#auth-password");
  const pwFill = container.querySelector("#auth-pw-fill");
  const pwRules = container.querySelector("#auth-pw-rules");
  if (setupRequired && pwInput && pwFill && pwRules) {
    bindPasswordMeter(pwInput, pwFill, pwRules);
  }

  const form = container.querySelector("#auth-form");
  const userInput = container.querySelector("#auth-username");
  const confirmInput = container.querySelector("#auth-confirm");
  const adminTokenInput = container.querySelector("#auth-admin-token");
  const errEl = container.querySelector("#auth-error");
  const submitBtn = container.querySelector("#auth-submit");

  if (userInput && window.matchMedia && window.matchMedia("(pointer: fine)").matches) {
    userInput.focus();
  }

  form?.addEventListener("submit", async (e) => {
    e.preventDefault();
    errEl.textContent = "";
    const username = userInput.value.trim().toLowerCase();
    const password = pwInput.value;

    if (setupRequired) {
      if (!USERNAME_RE.test(username)) {
        errEl.textContent = t("auth.err_username");
        userInput.focus();
        return;
      }
      const pwRes = checkPasswordPolicy(password);
      if (!pwRes.ok) {
        errEl.textContent = t(passwordErrorKey(pwRes));
        pwInput.focus();
        return;
      }
      const confirm = confirmInput.value;
      if (password !== confirm) {
        errEl.textContent = t("auth.err_password_match");
        confirmInput.focus();
        return;
      }
      if (!adminTokenInput || !adminTokenInput.value.trim()) {
        errEl.textContent = t("auth.err_admin_token");
        adminTokenInput?.focus();
        return;
      }
    } else if (!username || !password) {
      errEl.textContent = t("auth.err_invalid");
      (!username ? userInput : pwInput).focus();
      return;
    }

    const idleLabel = setupRequired ? t("auth.setup_submit") : t("auth.login_submit");
    submitBtn.disabled = true;
    submitBtn.textContent = setupRequired ? t("auth.creating_account") : t("auth.signing_in");
    try {
      const res = setupRequired
        ? await api.setup(username, password, adminTokenInput.value.trim())
        : await api.login(username, password);
      await onAuthenticated({ username: res.username, via: "session" });
    } catch (err) {
      if (err instanceof ApiError && err.status === 429) {
        errEl.textContent = t("auth.err_rate_limit");
      } else if (err instanceof ApiError && err.status === 409) {
        await onAuthenticated(null, { reloadStatus: true });
      } else if (err instanceof ApiError && err.status === 401) {
        errEl.textContent = setupRequired ? t("auth.err_admin_token") : t("auth.err_invalid");
        (setupRequired ? adminTokenInput : pwInput)?.focus();
      } else {
        errEl.textContent = err.message || t("common.unknown_error");
      }
    } finally {
      submitBtn.disabled = false;
      submitBtn.textContent = idleLabel;
    }
  });
}
