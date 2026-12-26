(function () {
  var PRESETS = {
    "slate-blue": { label: "Slate Blue", light: "#4b6fa5", dark: "#6b90c7" },
    "teal":       { label: "Teal",       light: "#3d7d7a", dark: "#5ca4a0" },
    "sage":       { label: "Sage",       light: "#4b7f5d", dark: "#6da680" },
    "indigo":     { label: "Indigo",     light: "#5a629d", dark: "#8088c4" },
    "amber":      { label: "Amber",      light: "#9a6c34", dark: "#c29152" },
    "rose":       { label: "Rose",       light: "#985467", dark: "#bf7689" },
    "graphite":   { label: "Graphite",   light: "#5c5c5c", dark: "#969696" }
  };

  function hexToRgb(hex) {
    var m = /^#?([0-9a-f]{6})$/i.exec(String(hex || "").trim());
    if (!m) return null;
    var n = parseInt(m[1], 16);
    return { r: (n >> 16) & 255, g: (n >> 8) & 255, b: n & 255 };
  }

  function rgbToHsl(r, g, b) {
    r /= 255; g /= 255; b /= 255;
    var max = Math.max(r, g, b), min = Math.min(r, g, b);
    var h = 0, s = 0, l = (max + min) / 2;
    if (max !== min) {
      var d = max - min;
      s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
      if (max === r) h = (g - b) / d + (g < b ? 6 : 0);
      else if (max === g) h = (b - r) / d + 2;
      else h = (r - g) / d + 4;
      h /= 6;
    }
    return { h: h * 360, s: s * 100, l: l * 100 };
  }

  function hslToHex(h, s, l) {
    s /= 100; l /= 100;
    var k = function (n) { return (n + h / 30) % 12; };
    var a = s * Math.min(l, 1 - l);
    var f = function (n) {
      var color = l - a * Math.max(-1, Math.min(k(n) - 3, Math.min(9 - k(n), 1)));
      return Math.round(255 * color).toString(16).padStart(2, "0");
    };
    return "#" + f(0) + f(8) + f(4);
  }

  // Clamp custom accents to calm, non-neon saturation and readable luminance.
  function normalizeCustomHex(hex, isDark) {
    var rgb = hexToRgb(hex);
    if (!rgb) return isDark ? PRESETS["slate-blue"].dark : PRESETS["slate-blue"].light;
    var hsl = rgbToHsl(rgb.r, rgb.g, rgb.b);
    var s = Math.min(hsl.s, 58);
    var l = isDark ? Math.max(54, Math.min(68, hsl.l)) : Math.max(32, Math.min(46, hsl.l));
    return hslToHex(hsl.h, s, l);
  }

  function relativeLuminance(hex) {
    var rgb = hexToRgb(hex);
    if (!rgb) return 0.3;
    var c = [rgb.r, rgb.g, rgb.b].map(function (v) {
      v /= 255;
      return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
  }

  function resolveMode(mode) {
    if (mode === "light" || mode === "dark") return mode;
    if (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) {
      return "dark";
    }
    return "light";
  }

  function getPrefs() {
    var theme = "system";
    var accent = "slate-blue";
    var accentCustom = "#4b6fa5";
    try {
      theme = localStorage.getItem("coreview.theme") || "system";
      accent = localStorage.getItem("coreview.accent") || "slate-blue";
      accentCustom = localStorage.getItem("coreview.accentCustom") || "#4b6fa5";
    } catch (_) {}
    if (theme !== "light" && theme !== "dark" && theme !== "system") theme = "system";
    if (accent !== "custom" && !PRESETS[accent]) accent = "slate-blue";
    return { theme: theme, accent: accent, accentCustom: accentCustom };
  }

  function apply(prefs) {
    var current = prefs || getPrefs();
    try {
      localStorage.setItem("coreview.theme", current.theme);
      localStorage.setItem("coreview.accent", current.accent);
      localStorage.setItem("coreview.accentCustom", current.accentCustom);
    } catch (_) {}

    var resolved = resolveMode(current.theme);
    var root = document.documentElement;
    root.setAttribute("data-theme", resolved);

    var isDark = resolved === "dark";
    var accentHex = current.accent === "custom"
      ? normalizeCustomHex(current.accentCustom, isDark)
      : PRESETS[current.accent][resolved];

    root.style.setProperty("--accent", accentHex);
    var lum = relativeLuminance(accentHex);
    root.style.setProperty("--accent-fg", lum > 0.22 ? "#1a1a1a" : "#f5f5f5");
    var metaTheme = document.querySelector('meta[name="theme-color"]');
    if (metaTheme) metaTheme.setAttribute("content", isDark ? "#161616" : "#eaeaea");
    return { theme: current.theme, resolvedTheme: resolved, accent: current.accent, accentHex: accentHex };
  }

  apply();

  if (window.matchMedia) {
    var mq = window.matchMedia("(prefers-color-scheme: dark)");
    var onChange = function () {
      if (getPrefs().theme === "system") apply();
    };
    if (mq.addEventListener) mq.addEventListener("change", onChange);
    else if (mq.addListener) mq.addListener(onChange);
  }

  window.CoreViewTheme = {
    PRESETS: PRESETS,
    getPrefs: getPrefs,
    apply: apply
  };
})();
