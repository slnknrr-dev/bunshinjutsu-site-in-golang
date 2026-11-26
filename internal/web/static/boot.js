// Runs before first paint: apply saved skin/theme (see app.js for the toggles).
try {
  var d = document.documentElement, s = localStorage;
  d.dataset.theme = s.getItem("theme") || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
  d.dataset.skin = s.getItem("skin") || "strict";
} catch (e) {}
