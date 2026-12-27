// Monochrome 1.5px stroke SVG icons (consistent weight and geometry)

const PATHS = {
  brand: `<rect x="3" y="3" width="18" height="18" rx="4.5"/><path d="M7.5 13h2.2l1.6-4.2 2.4 6.4 1.5-3.2h1.3"/>`,
  dashboard: `<rect x="3" y="3" width="7.5" height="7.5" rx="2"/><rect x="13.5" y="3" width="7.5" height="7.5" rx="2"/><rect x="3" y="13.5" width="7.5" height="7.5" rx="2"/><rect x="13.5" y="13.5" width="7.5" height="7.5" rx="2"/>`,
  activity: `<path d="M3 12h3.5l2.2-6 3.8 12 2.6-8 1.9 2H21"/>`,
  clock: `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.2 2"/>`,
  bell: `<path d="M6.5 9.5a5.5 5.5 0 0 1 11 0c0 4.5 1.8 6 1.8 6H4.7s1.8-1.5 1.8-6Z"/><path d="M10 18.5a2 2 0 0 0 4 0"/>`,
  shield: `<path d="M12 3 4.5 6.2v5.3c0 4.8 3.2 8.6 7.5 9.5 4.3-.9 7.5-4.7 7.5-9.5V6.2L12 3Z"/><path d="M9.5 12.2 11.2 14l3.6-3.8"/>`,
  settings: `<circle cx="12" cy="12" r="3.1"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a1.9 1.9 0 0 1-2.69 2.69l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a1.9 1.9 0 0 1-3.8 0v-.09a1.65 1.65 0 0 0-1.08-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a1.9 1.9 0 1 1-2.69-2.69l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a1.9 1.9 0 0 1 0-3.8h.09a1.65 1.65 0 0 0 1.51-1.08 1.65 1.65 0 0 0-.33-1.82l-.06-.06a1.9 1.9 0 1 1 2.69-2.69l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a1.9 1.9 0 0 1 3.8 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a1.9 1.9 0 1 1 2.69 2.69l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a1.9 1.9 0 0 1 0 3.8h-.09a1.65 1.65 0 0 0-1.51 1Z"/>`,
  plus: `<path d="M12 5v14M5 12h14"/>`,
  chevronDown: `<path d="m6.5 9.5 5.5 5 5.5-5"/>`,
  check: `<path d="m5 12.5 4.2 4.2L19 7"/>`,
  copy: `<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a1.5 1.5 0 0 1-1.5-1.5v-9A1.5 1.5 0 0 1 4 3h9A1.5 1.5 0 0 1 14.5 4.5V6"/>`,
  refresh: `<path d="M20 11a8 8 0 0 0-14.6-4.4L3.5 8.5M3.5 4v4.5H8"/><path d="M4 13a8 8 0 0 0 14.6 4.4l1.9-1.9M20.5 20v-4.5H16"/>`,
  pause: `<rect x="6.5" y="5" width="3.5" height="14" rx="1"/><rect x="14" y="5" width="3.5" height="14" rx="1"/>`,
  play: `<path d="M7 5.5 18 12 7 18.5V5.5Z"/>`,
  logout: `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="M16 17l5-5-5-5M21 12H9"/>`,
  server: `<rect x="3" y="4" width="18" height="6.5" rx="2"/><rect x="3" y="13.5" width="18" height="6.5" rx="2"/><circle cx="7" cy="7.25" r=".75" fill="currentColor"/><circle cx="7" cy="16.75" r=".75" fill="currentColor"/>`,
  laptop: `<rect x="4" y="5" width="16" height="11" rx="2"/><path d="M2.5 19h19"/>`,
  smartphone: `<rect x="7" y="2.5" width="10" height="19" rx="2.2"/><path d="M11 18.2h2"/>`,
  layers: `<path d="m12 3 9 4.8-9 4.8-9-4.8L12 3Z"/><path d="m3 12.2 9 4.8 9-4.8"/><path d="m3 16.5 9 4.8 9-4.8"/>`,
  trash: `<path d="M4 7h16M9.5 4h5M9.5 11v6M14.5 11v6M6.5 7l.8 12a2 2 0 0 0 2 1.8h5.4a2 2 0 0 0 2-1.8L17.5 7"/>`,
  edit: `<path d="M16.5 4.5a2.1 2.1 0 0 1 3 3L8 19l-4 1 1-4L16.5 4.5Z"/>`,
  alertTriangle: `<path d="m12 3.8 9 15.7H3L12 3.8Z"/><path d="M12 10v4.2M12 17.2v.1"/>`,
  x: `<path d="M6 6l12 12M18 6 6 18"/>`,
  menu: `<path d="M4 7h16M4 12h16M4 17h16"/>`,
  sun: `<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2.5 12h2M19.5 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>`,
  moon: `<path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5Z"/>`,
  monitor: `<rect x="3" y="4" width="18" height="12.5" rx="2"/><path d="M8.5 20h7M12 16.5V20"/>`,
  send: `<path d="m21 3-9.5 18-2.8-7.7L1 10.5 21 3Z"/><path d="M21 3 9 13.3"/>`,
  arrowUp: `<path d="M12 19V5M6 11l6-6 6 6"/>`,
  arrowDown: `<path d="M12 5v14M6 13l6 6 6-6"/>`,
  sliders: `<path d="M4 6h16M4 12h16M4 18h16"/><circle cx="8" cy="6" r="2" fill="var(--bg-surface)"/><circle cx="16" cy="12" r="2" fill="var(--bg-surface)"/><circle cx="10" cy="18" r="2" fill="var(--bg-surface)"/>`,
  cpu: `<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9 1v3M15 1v3M9 20v3M15 20v3M1 9h3M1 15h3M20 9h3M20 15h3"/>`,
  puzzle: `<path d="M11 3a2 2 0 0 1 4 0v2h3a1 1 0 0 1 1 1v4h-2a2 2 0 0 0 0 4h2v4a1 1 0 0 1-1 1h-4v-2a2 2 0 0 0-4 0v2H6a1 1 0 0 1-1-1v-3h2a2 2 0 0 0 0-4H5V6a1 1 0 0 1 1-1h5V3Z"/>`
};

export function icon(name, cls = "") {
  const path = PATHS[name] || PATHS.activity;
  const classes = cls ? `icon ${cls}` : "icon";
  return `<svg class="${classes}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${path}</svg>`;
}

export function deviceClassIcon(deviceClass) {
  if (deviceClass === "server") return "server";
  if (deviceClass === "android_economical" || deviceClass === "android_fgs") return "smartphone";
  return "laptop";
}
