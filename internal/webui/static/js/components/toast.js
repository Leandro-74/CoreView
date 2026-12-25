import { esc } from "../format.js";
import { icon } from "../icons.js";

const region = () => document.getElementById("toast-region");

export function showToast(message, kind = "info") {
  const host = region();
  if (!host) return;
  const el = document.createElement("div");
  el.className = `toast is-${kind}`;
  const ic = kind === "error" ? icon("alertTriangle") : kind === "success" ? icon("check") : icon("activity");
  el.innerHTML = `${ic}<span>${esc(message)}</span>`;
  host.appendChild(el);
  setTimeout(() => {
    el.style.opacity = "0";
    el.style.transform = "translateY(6px)";
    el.style.transition = "opacity 160ms ease, transform 160ms ease";
    setTimeout(() => el.remove(), 180);
  }, 3400);
}
