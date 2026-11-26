// Mobile: bottom tab bar, sheets (search / menu / profile / roles / preview), filters sheet, long-press preview.
(() => {
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const d = document.documentElement;
  const store = {
    get: (k) => { try { return localStorage.getItem(k); } catch { return null; } },
    set: (k, v) => { try { localStorage.setItem(k, v); } catch {} },
  };
  const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const bg = $("[data-sheet-bg]");

  // ---------- sheets ----------
  let openSheet = null;
  const lock = (on) => d.classList.toggle("sheet-open", on);
  const open = (id) => {
    if (openSheet) close(true);
    const s = document.getElementById(id);
    if (!s) return;
    s.hidden = false; bg.hidden = false;
    requestAnimationFrame(() => { s.classList.add("in"); bg.classList.add("in"); });
    openSheet = s; lock(true);
    $$(`[data-sheet-open="${id}"]`).forEach((b) => b.classList.add("pressed"));
    if (id === "sh-search") setTimeout(() => $("[data-msearch]")?.focus(), 250);
  };
  const close = (instant) => {
    const s = openSheet;
    if (!s) return;
    $$(`[data-sheet-open="${s.id}"]`).forEach((b) => b.classList.remove("pressed"));
    s.classList.remove("in"); bg.classList.remove("in");
    openSheet = null; lock(false);
    const done = () => { if (!s.classList.contains("in")) { s.hidden = true; if (!openSheet) bg.hidden = true; } };
    instant ? done() : setTimeout(done, 220);
  };
  window.openSheet = open; window.closeSheet = close;
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-sheet-open]");
    if (b) { e.preventDefault(); openSheet?.id === b.dataset.sheetOpen ? close() : open(b.dataset.sheetOpen); }
  });
  bg?.addEventListener("click", () => { close(); closeFilters(); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") { close(); closeFilters(); } });

  // swipe down to close
  $$("[data-sheet]").forEach((s) => {
    let y0 = 0, dy = 0, drag = false;
    s.addEventListener("touchstart", (e) => { if (s.scrollTop > 0) return; y0 = e.touches[0].clientY; drag = true; dy = 0; }, { passive: true });
    s.addEventListener("touchmove", (e) => {
      if (!drag) return;
      dy = Math.max(0, e.touches[0].clientY - y0);
      s.style.transform = `translateY(${dy}px)`;
    }, { passive: true });
    s.addEventListener("touchend", () => { if (!drag) return; drag = false; s.style.transform = ""; if (dy > 90) close(); });
  });

  // ---------- skin / theme segmented controls ----------
  const syncSeg = () => $$("[data-seg]").forEach((g) => $$("button", g).forEach((b) => b.classList.toggle("on", d.dataset[g.dataset.seg] === b.dataset.v)));
  $$("[data-seg] button").forEach((b) => b.addEventListener("click", () => {
    const k = b.closest("[data-seg]").dataset.seg;
    d.dataset[k] = b.dataset.v; store.set(k, b.dataset.v); syncSeg();
  }));
  syncSeg();
  new MutationObserver(syncSeg).observe(d, { attributes: true, attributeFilter: ["data-skin", "data-theme"] });

  // ---------- mobile search sheet ----------
  const ms = $("[data-msearch]"), box = $("[data-msugg]");
  const recent = () => { try { return JSON.parse(store.get("recent") || "[]"); } catch { return []; } };
  const drawRecent = () => {
    const r = recent(), wrap = $("[data-recent-wrap]");
    if (!wrap) return;
    wrap.hidden = !r.length;
    $("[data-recent]").innerHTML = r.map((q) => `<a class="chip sm" href="/search?q=${encodeURIComponent(q)}">${esc(q)}</a>`).join("");
  };
  drawRecent();
  $(".sheet-search")?.addEventListener("submit", () => {
    const q = ms.value.trim();
    if (q) store.set("recent", JSON.stringify([q, ...recent().filter((x) => x !== q)].slice(0, 8)));
  });
  let tm = 0;
  ms?.addEventListener("input", () => {
    clearTimeout(tm);
    const q = ms.value.trim();
    if (q.length < 2) { box.innerHTML = ""; return; }
    tm = setTimeout(async () => {
      const j = await fetch(`/api/suggest?q=${encodeURIComponent(q)}`).then((r) => r.json());
      box.innerHTML = j.groups.map((g) => `<div class="sugg-h">${esc(g.label)}</div>${g.items.map((it) => `<a href="${it.href}"><img src="${it.img}" alt=""><span><b>${esc(it.label)}</b><small>${esc(it.sub)}</small></span></a>`).join("")}`).join("")
        || `<p class="muted small">Ничего — нажмите «Найти» для полного поиска.</p>`;
    }, 160);
  });
  $$("[data-mrefine]").forEach((b) => b.addEventListener("click", () => {
    ms.value = (ms.value.trim() + ` ${b.dataset.mrefine}:""`).trim();
    ms.focus(); ms.setSelectionRange(ms.value.length - 1, ms.value.length - 1);
  }));

  // ---------- catalog filters as a sheet ----------
  const filters = $("[data-filters]");
  const closeFilters = () => {
    if (!filters?.classList.contains("open")) return;
    filters.classList.remove("open"); bg.classList.remove("in"); lock(false);
    setTimeout(() => { if (!openSheet) bg.hidden = true; }, 220);
  };
  $("[data-filters-open]")?.addEventListener("click", () => {
    filters.classList.add("open"); bg.hidden = false; requestAnimationFrame(() => bg.classList.add("in")); lock(true);
  });
  $("[data-filters-close]")?.addEventListener("click", closeFilters);
  $("[data-msort]")?.addEventListener("change", (e) => {
    const q = new URLSearchParams(location.search); q.set("sort", e.target.value); q.delete("page"); location.search = q;
  });

  // ---------- tab bar: hide on scroll down, show on scroll up ----------
  const bar = $("[data-tabbar]");
  let lastY = scrollY;
  addEventListener("scroll", () => {
    const y = scrollY;
    if (Math.abs(y - lastY) < 8) return;
    d.classList.toggle("bar-hidden", y > lastY && y > 120 && !openSheet);
    lastY = y;
  }, { passive: true });
  void bar;

  // ---------- long-press preview on touch ----------
  const STATUS = { ongoing: "Выходит", finished: "Завершён", announced: "Анонс" };
  let lp = 0, suppress = false, sx = 0, sy = 0;
  document.addEventListener("touchstart", (e) => {
    const el = e.target.closest("[data-preview]");
    if (!el) return;
    suppress = false; sx = e.touches[0].clientX; sy = e.touches[0].clientY;
    lp = setTimeout(async () => {
      suppress = true;
      navigator.vibrate?.(15);
      const j = await fetch(`/api/preview/${el.dataset.preview}`).then((r) => r.json());
      $("[data-mpv]").innerHTML = `<div class="mpv">
        <img src="${j.poster}" alt="">
        <div><h3>${esc(j.title)}</h3><div class="muted">${esc(j.orig)}</div>
          <div class="ratings"><span class="rbox site">★ ${j.ratings.site}<small>сайт</small></span><span class="rbox kp">${j.ratings.kp}<small>КП</small></span><span class="rbox imdb">${j.ratings.imdb}<small>IMDb</small></span></div>
          <div class="small">${esc(j.kind)} · ${j.year} · ${STATUS[j.status]} · ${j.countries.map(esc).join(", ")}</div>
          <div class="small muted">${j.genres.map(esc).join(", ")}</div></div></div>
        <p class="mpv-desc">${esc(j.description)}</p>
        ${j.access ? `<p class="pv-lock">🔒 Уровень допуска ${j.access}</p>` : ""}
        <div class="row-gap"><a class="btn" href="${j.url}">▶ Открыть</a><button class="btn ghost" data-toast="Добавлено в «Посмотреть позже»">＋ Позже</button></div>`;
      open("sh-preview");
    }, 450);
  }, { passive: true });
  document.addEventListener("touchmove", (e) => {
    if (Math.hypot(e.touches[0].clientX - sx, e.touches[0].clientY - sy) > 10) clearTimeout(lp);
  }, { passive: true });
  document.addEventListener("touchend", () => clearTimeout(lp));
  document.addEventListener("click", (e) => { if (suppress && e.target.closest("[data-preview]")) { e.preventDefault(); suppress = false; } }, true);
  document.addEventListener("contextmenu", (e) => { if (e.target.closest("[data-preview]") && matchMedia("(hover: none)").matches) e.preventDefault(); });
})();
