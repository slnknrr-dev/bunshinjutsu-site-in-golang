// Vanilla JS for the mockup: themes, hover preview, filters, tabs, fake actions.
(() => {
  const d = document.documentElement;
  const store = {
    get: (k) => { try { return localStorage.getItem(k); } catch { return null; } },
    set: (k, v) => { try { localStorage.setItem(k, v); } catch {} },
  };
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];

  // ---------- theme / skin ----------
  const setSkin = (v) => { d.dataset.skin = v; store.set("skin", v); syncPrefs(); };
  const setTheme = (v) => { d.dataset.theme = v; store.set("theme", v); syncPrefs(); };
  $("[data-set-skin]")?.addEventListener("click", () => setSkin(d.dataset.skin === "retro" ? "strict" : "retro"));
  $("[data-set-theme]")?.addEventListener("click", () => setTheme(d.dataset.theme === "dark" ? "light" : "dark"));
  const syncPrefs = () => {
    const s = $("[data-pref-skin]"), t = $("[data-pref-theme]");
    if (s) s.value = d.dataset.skin;
    if (t) t.value = d.dataset.theme;
  };
  $("[data-pref-skin]")?.addEventListener("change", (e) => setSkin(e.target.value));
  $("[data-pref-theme]")?.addEventListener("change", (e) => setTheme(e.target.value));
  syncPrefs();

  $("[data-burger]")?.addEventListener("click", () => $(".mainnav").classList.toggle("open"));

  // close <details> dropdowns on outside click
  document.addEventListener("click", (e) => {
    $$("details.dd[open], details.msel[open]").forEach((dt) => { if (!dt.contains(e.target)) dt.open = false; });
  });

  // ---------- toast & fake actions ----------
  const toast = (msg) => {
    const t = $("#toast");
    t.textContent = msg; t.hidden = false;
    clearTimeout(toast.tm); toast.tm = setTimeout(() => (t.hidden = true), 2600);
  };
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-toast]");
    if (!b) return;
    e.preventDefault();
    toast(b.dataset.toast);
    if (b.hasAttribute("data-remove")) b.closest(".q-item")?.remove();
  });
  $$("form[data-fake]").forEach((f) => f.addEventListener("submit", (e) => { e.preventDefault(); toast(f.dataset.fake); f.reset?.(); }));

  // ---------- tabs ----------
  $$("[data-tabs]").forEach((bar) => {
    const btns = $$("button", bar);
    btns.forEach((b) => b.addEventListener("click", () => {
      btns.forEach((x) => x.classList.toggle("on", x === b));
      const id = b.dataset.tab;
      if (!id) return;
      if (bar.dataset.tabs === "latest") {
        $$(".strip .ep-card").forEach((c) => (c.hidden = id !== "all" && c.dataset.kind !== id));
      } else {
        const ids = btns.map((x) => x.dataset.tab);
        $$("[data-panel]").filter((p) => ids.includes(p.dataset.panel)).forEach((p) => (p.hidden = p.dataset.panel !== id));
      }
    }));
  });
  if (location.hash === "#comments") $('[data-tab="comments"]')?.click();

  // ---------- player ----------
  $$("[data-player]").forEach((p) => p.addEventListener("click", () => p.classList.toggle("playing")));

  // ---------- clamp (lordfilm "Развернуть описание") ----------
  $$("[data-unclamp]").forEach((b) => b.addEventListener("click", () => {
    const c = b.previousElementSibling;
    c.classList.toggle("open");
    b.textContent = c.classList.contains("open") ? "Свернуть описание" : "Развернуть описание";
  }));

  // ---------- dual range sliders ----------
  $$("[data-range]").forEach((r) => {
    const [a, b] = $$("input[type=range]", r);
    const fill = $(".range-fill", r), lo = $("[data-lo]", r), hi = $("[data-hi]", r);
    const upd = (e) => {
      let x = +a.value, y = +b.value;
      if (x > y) { if (e?.target === a) a.value = x = y; else b.value = y = x; }
      const min = +a.min, max = +a.max;
      fill.style.left = ((x - min) / (max - min)) * 100 + "%";
      fill.style.right = (100 - ((y - min) / (max - min)) * 100) + "%";
      lo.textContent = x; hi.textContent = y;
    };
    a.addEventListener("input", upd); b.addEventListener("input", upd); upd();
  });

  // ---------- multi-select summary ----------
  $$("[data-msel]").forEach((m) => {
    const lab = $(".msel-label", m);
    m.addEventListener("change", () => {
      const sel = $$("input:checked", m).map((i) => i.dataset.label || i.value);
      lab.textContent = sel.length ? sel.join(", ") : lab.dataset.empty;
    });
  });

  // ---------- hover preview (fanserials-like) ----------
  const pv = $("#pv");
  const cache = new Map();
  let timer = 0, cur = null;
  const STATUS = { ongoing: "Выходит", finished: "Завершён", announced: "Анонс" };
  const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const render = (j) => `
    <div class="pv-img"><img src="${j.poster}" alt=""><span class="btn">▶ Трейлер</span></div>
    <div><h4>${esc(j.title)}</h4><div class="pv-orig">${esc(j.orig)}</div>
      <dl>
        <dt>Рейтинг:</dt><dd>★ ${j.ratings.site} · КП ${j.ratings.kp} · IMDb ${j.ratings.imdb}</dd>
        <dt>Тип:</dt><dd>${esc(j.kind)}${j.seasons ? `, ${j.seasons} сез. / ${j.episodes} сер.` : `, ${j.duration} мин`}</dd>
        <dt>Жанр:</dt><dd>${j.genres.map(esc).join(", ")}</dd>
        <dt>Год:</dt><dd>${j.year} · ${STATUS[j.status]}</dd>
        <dt>Страна:</dt><dd>${j.countries.map(esc).join(", ")}</dd>
      </dl>
      <p>${esc(j.description)}</p>
      ${j.access ? `<div class="pv-lock">🔒 Уровень допуска ${j.access}</div>` : ""}
    </div>`;
  const place = (el) => {
    const r = el.getBoundingClientRect(), w = 420, h = pv.offsetHeight || 260;
    let x = r.right + 12;
    if (x + w > innerWidth - 8) x = r.left - w - 12;
    if (x < 8) x = Math.min(innerWidth - w - 8, r.left);
    let y = r.top + r.height / 2 - h / 2;
    y = Math.max(60, Math.min(innerHeight - h - 8, y));
    pv.style.left = x + "px"; pv.style.top = y + "px";
  };
  const show = async (el) => {
    const slug = el.dataset.preview;
    if (!cache.has(slug)) cache.set(slug, fetch(`/api/preview/${slug}`).then((r) => r.json()));
    const j = await cache.get(slug);
    if (cur !== el) return;
    pv.innerHTML = render(j); pv.hidden = false; place(el);
  };
  document.addEventListener("mouseover", (e) => {
    const el = e.target.closest("[data-preview]");
    if (el === cur) return;
    cur = el; clearTimeout(timer); pv.hidden = true;
    if (el && matchMedia("(hover: hover)").matches) timer = setTimeout(() => show(el), 350);
  });
  addEventListener("scroll", () => { pv.hidden = true; cur = null; clearTimeout(timer); }, { passive: true });

  // admin: timed achievement moment capture
  $("[data-tach-form]")?.addEventListener("hp:capture", (e) => { $("[data-tach-moment]").value = e.detail.label; });

  // search: "＋ Режиссёр" appends режиссёр:"" and puts the caret between the quotes
  const si = $("[data-search-input]");
  $$("[data-refine]").forEach((b) => b.addEventListener("click", () => {
    if (!si) return;
    si.value = (si.value.trim() + ` ${b.dataset.refine}:""`).trim();
    si.focus(); si.setSelectionRange(si.value.length - 1, si.value.length - 1);
  }));
})();
