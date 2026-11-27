// Runs before first paint: the visitor's saved skin/theme (see app.js for the toggles),
// else the site's defaults from <html data-skin data-site-theme>; data-lock ignores the visitor (SITE_RND §5).
try {
  var d = document.documentElement, s = localStorage, lock = d.hasAttribute("data-lock"), th = d.dataset.siteTheme;
  if (th !== "dark" && th !== "light") th = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  d.dataset.theme = (!lock && s.getItem("theme")) || th;
  d.dataset.skin = (!lock && s.getItem("skin")) || d.dataset.skin;
} catch (e) {}
