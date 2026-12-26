import { esc } from "./format.js";
import { t } from "./i18n.js";

const RE_UPPER = /\p{Lu}/u;
const RE_LOWER = /\p{Ll}/u;
const RE_DIGIT = /\p{Nd}/u;
const RE_SPECIAL = /[\p{P}\p{S}]/u;

export function checkPasswordPolicy(pw) {
  const s = String(pw || "");
  const len = [...s].length;
  const minLen = len >= 8;
  const maxLen = len <= 256;
  const hasUpper = RE_UPPER.test(s);
  const hasLower = RE_LOWER.test(s);
  const hasDigit = RE_DIGIT.test(s);
  const hasSpecial = RE_SPECIAL.test(s);
  const score = [minLen, hasUpper, hasLower, hasDigit, hasSpecial].filter(Boolean).length;
  return {
    ok: minLen && maxLen && hasUpper && hasLower && hasDigit && hasSpecial,
    len,
    minLen,
    maxLen,
    hasUpper,
    hasLower,
    hasDigit,
    hasSpecial,
    score
  };
}

export function passwordErrorKey(res) {
  if (!res.maxLen) return "auth.err_password_long";
  if (!res.minLen) return "auth.err_password_len";
  return "auth.err_password_policy";
}

export function renderPasswordHintsHtml(res) {
  const items = [
    { ok: res.minLen, key: "auth.pw_rule_len" },
    { ok: res.hasUpper, key: "auth.pw_rule_upper" },
    { ok: res.hasLower, key: "auth.pw_rule_lower" },
    { ok: res.hasDigit, key: "auth.pw_rule_digit" },
    { ok: res.hasSpecial, key: "auth.pw_rule_special" }
  ];
  return items.map((it) =>
    `<span class="pw-rule ${it.ok ? "is-met" : ""}">${esc(t(it.key))}</span>`
  ).join("");
}

export function bindPasswordMeter(input, fillEl, rulesEl) {
  if (!input || !fillEl || !rulesEl) return () => {};
  const update = () => {
    const res = checkPasswordPolicy(input.value);
    const pct = res.len === 0 ? 0 : Math.round((res.score / 5) * 100);
    fillEl.style.width = `${pct}%`;
    fillEl.classList.toggle("is-ok", res.ok);
    rulesEl.innerHTML = renderPasswordHintsHtml(res);
  };
  input.addEventListener("input", update);
  update();
  return update;
}
