// Player: <video> with the mockup's menus. HLS (fMP4) goes through Media Source Extensions
// where the browser has no native HLS; otherwise native HLS or the single file (VIDEO_RND §5).
(() => {
  "use strict";
  const AHEAD = 30, BEHIND = 60;
  const fmt = (s) => {
    s = Math.max(0, Math.floor(s || 0));
    const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), x = s % 60;
    return (h ? h + ":" + String(m).padStart(2, "0") : m) + ":" + String(x).padStart(2, "0");
  };
  const attrs = (s) => {
    const o = {};
    s.replace(/([A-Z0-9-]+)=("([^"]*)"|[^,]*)/g, (_, k, v, q) => { o[k] = q !== undefined ? q : v; return ""; });
    return o;
  };
  const abs = (base, u) => new URL(u, base).href;
  const get = async (url, type, signal) => {
    const t0 = performance.now();
    const r = await fetch(url, { credentials: "same-origin", signal });
    if (!r.ok) throw new Error(r.status + " " + url);
    const body = type === "text" ? await r.text() : await r.arrayBuffer();
    return { body, ms: Math.max(1, performance.now() - t0) };
  };

  function parseMaster(src, base) {
    const m = { variants: [], audio: [], subs: [] }, lines = src.split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const l = lines[i].trim();
      if (l.startsWith("#EXT-X-MEDIA:")) {
        const a = attrs(l.slice(13)), t = { name: a.NAME || a.LANGUAGE || "?", lang: a.LANGUAGE || "", def: a.DEFAULT === "YES", forced: a.FORCED === "YES", uri: a.URI ? abs(base, a.URI) : "" };
        if (a.TYPE === "AUDIO") m.audio.push(t); else if (a.TYPE === "SUBTITLES") m.subs.push(t);
      } else if (l.startsWith("#EXT-X-STREAM-INF:")) {
        const a = attrs(l.slice(18)), [w, h] = (a.RESOLUTION || "0x0").split("x").map(Number);
        m.variants.push({ bw: +a.BANDWIDTH || 0, w, h, codecs: (a.CODECS || "").split(",").map((x) => x.trim()), uri: abs(base, lines[++i].trim()) });
      }
    }
    m.variants.sort((a, b) => a.bw - b.bw);
    return m;
  }
  function parseMedia(src, base) {
    const p = { init: "", segs: [], total: 0 };
    let dur = 0;
    for (const raw of src.split(/\r?\n/)) {
      const l = raw.trim();
      if (l.startsWith("#EXT-X-MAP:")) p.init = abs(base, attrs(l.slice(11)).URI);
      else if (l.startsWith("#EXTINF:")) dur = parseFloat(l.slice(8));
      else if (l && !l.startsWith("#")) { p.segs.push({ uri: abs(base, l), start: p.total, dur }); p.total += dur; }
    }
    return p;
  }

  // One SourceBuffer fed segment by segment from a media playlist.
  class Track {
    constructor(ms, mime) { this.sb = ms.addSourceBuffer(mime); this.pl = null; this.needInit = true; this.busy = false; this.done = false; }
    wait(fn) {
      return new Promise((res, rej) => {
        const ok = () => { off(); res(); }, bad = () => { off(); rej(new Error("SourceBuffer")); };
        const off = () => { this.sb.removeEventListener("updateend", ok); this.sb.removeEventListener("error", bad); };
        this.sb.addEventListener("updateend", ok); this.sb.addEventListener("error", bad);
        try { fn(); } catch (e) { off(); rej(e); }
      });
    }
    end(t) {
      const b = this.sb.buffered;
      for (let i = 0; i < b.length; i++) if (b.start(i) <= t + 0.25 && b.end(i) > t) return b.end(i);
      return t;
    }
    use(pl) { this.pl = pl; this.needInit = true; this.done = false; }
  }

  function init(root) {
    const cfg = JSON.parse(root.dataset.hp);
    const $ = (s) => root.querySelector(s), $$ = (s) => [...root.querySelectorAll(s)];
    const video = $("video"), range = $(".hp-line input"), prog = $(".hp-prog"), buf = $(".hp-buf");
    const cur = $("[data-hp-cur]"), durEl = $("[data-hp-dur]"), toastEl = $(".hp-toast"), sub = $(".hp-sub");
    video.removeAttribute("controls");
    root.tabIndex = 0;
    const toast = (html, ms = 2400) => {
      toastEl.innerHTML = html; toastEl.hidden = false;
      clearTimeout(toast.tm); toast.tm = setTimeout(() => (toastEl.hidden = true), ms);
    };
    const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
    const fire = (name, detail) => root.dispatchEvent(new CustomEvent(name, { bubbles: true, detail }));
    const post = (url, data) => fetch(url, { method: "POST", credentials: "same-origin", body: new URLSearchParams({ ...data, _csrf: cfg.csrf }) });

    // ---------- watching and timed moments (ACHIEVEMENTS_RND §4) ----------
    const part = { title: cfg.tid, s: cfg.s || 0, e: cfg.e || 0 };
    let sentAt = 0, segStart = cfg.start || 0;
    const sendWatch = () => {
      if (!cfg.user || !(video.duration > 0)) return;
      sentAt = Date.now();
      post("/watch", { ...part, pos: video.currentTime.toFixed(1), dur: video.duration.toFixed(1) }).catch(() => {});
    };
    const got = new Set((cfg.timed || []).filter((a) => a.got).map((a) => a.id));
    const marks = $(".hp-marks");
    const drawMarks = () => {
      if (!marks || !(video.duration > 0)) return;
      marks.innerHTML = (cfg.timed || []).filter((a) => got.has(a.id))
        .map((a) => `<i style="left:${(a.t / video.duration) * 100}%" title="${esc(a.title)}">${esc(a.icon)}</i>`).join("");
    };
    const claiming = new Set();
    const checkTimed = () => {
      const t = video.currentTime, margin = (video.duration || 0) * 0.03;
      for (const a of cfg.timed || []) {
        if (got.has(a.id) || claiming.has(a.id) || !(t >= a.t + margin && segStart <= a.t - margin)) continue;
        if (!cfg.user) { claiming.add(a.id); toast(`<span class="hp-ach-ico">${esc(a.icon)}</span><span>Войдите, чтобы получить ачивку «${esc(a.title)}»</span>`, 4000); continue; }
        claiming.add(a.id);
        post("/achievements/timed/" + a.id, {}).then((r) => {
          if (!r.ok) return;
          got.add(a.id); drawMarks();
          toast(`<span class="hp-ach-ico">${esc(a.icon)}</span><span><b>Ачивка: ${esc(a.title)}</b><br><small>${esc(a.desc)} · без перемотки ±3%</small></span>`, 5000);
          fire("hp:achievement", a);
        }).catch(() => claiming.delete(a.id));
      }
    };
    video.addEventListener("seeked", () => { segStart = video.currentTime; });
    video.addEventListener("timeupdate", () => {
      if (video.paused) return;
      checkTimed();
      if (Date.now() - sentAt >= 30000) sendWatch();
    });
    video.addEventListener("pause", sendWatch);
    video.addEventListener("ended", sendWatch);
    video.addEventListener("durationchange", drawMarks);

    // 📸 the current frame drawn by the browser and sent as JPEG: no ffmpeg (PERSONA_RND §9)
    // Anti-fingerprinting (LibreWolf, Tor Browser) returns made-up pixels: a known square read back tells.
    const canvasReadable = () => {
      try {
        const c = document.createElement("canvas"), g = c.getContext("2d");
        c.width = c.height = 4;
        g.fillStyle = "#ff0000"; g.fillRect(0, 0, 4, 4);
        const d = g.getImageData(1, 1, 1, 1).data;
        return d[0] === 255 && d[1] === 0 && d[2] === 0;
      } catch (e) { return false; }
    };
    const cap = $("[data-hp-capture]");
    if (cap && cfg.capture) {
      cap.hidden = false;
      cap.addEventListener("click", (e) => {
        e.stopPropagation();
        if (!video.videoWidth) { toast("Кадр ещё не загружен"); return; }
        if (!canvasReadable()) { toast("⚠ Браузер не отдаёт пиксели кадра (защита от отпечатков). Разрешите сайту извлекать данные canvas или снимите кадр в другом браузере.", 7000); return; }
        const k = Math.min(1, 1280 / video.videoWidth), c = document.createElement("canvas");
        c.width = Math.round(video.videoWidth * k); c.height = Math.round(video.videoHeight * k);
        c.getContext("2d").drawImage(video, 0, 0, c.width, c.height);
        const t = Math.floor(video.currentTime);
        c.toBlob((blob) => {
          if (!blob) { toast("⚠ Кадр не снялся"); return; }
          const fd = new FormData();
          fd.append("_csrf", cfg.csrf); fd.append("title", cfg.tid); fd.append("s", cfg.s || 0); fd.append("e", cfg.e || 0); fd.append("t", t);
          fd.append("file", blob, "frame.jpg");
          fetch("/frames", { method: "POST", credentials: "same-origin", body: fd })
            .then((r) => (r.ok ? r.json() : r.text().then((x) => Promise.reject(new Error(x)))))
            .then((f) => {
              toast(`<img src="${esc(f.src)}" alt="" style="width:96px;border-radius:3px"><span><b>📸 Момент захвачен: ${fmt(t)}</b><br><small>Выберите его в форме поста или цитаты на странице личности или студии</small></span>`, 6000);
              fire("hp:capture", { ...f, t });
            })
            .catch((err) => toast("⚠ " + esc(String(err.message || err).slice(0, 120)), 5000));
        }, "image/jpeg", 0.85);
      });
    }

    // ---------- controls ----------
    const render = () => {
      const d = video.duration || 0, t = video.currentTime || 0;
      prog.style.width = d ? (t / d) * 100 + "%" : "0";
      let be = 0;
      for (let i = 0; i < video.buffered.length; i++) if (video.buffered.start(i) <= t + 0.5) be = Math.max(be, video.buffered.end(i));
      buf.style.width = d ? Math.min(100, (be / d) * 100) + "%" : "0";
      if (document.activeElement !== range) range.value = t;
      cur.textContent = fmt(t);
      root.classList.toggle("playing", !video.paused);
      $$(".hp-pp").forEach((b) => (b.textContent = video.paused ? "▶" : "❚❚"));
    };
    const toggle = () => (video.paused ? video.play().catch(() => {}) : video.pause());
    const seek = (to) => { video.currentTime = Math.max(0, Math.min(video.duration || 0, to)); };
    video.addEventListener("timeupdate", () => { render(); fire("hp:time", { t: video.currentTime }); });
    video.addEventListener("play", () => { render(); fire("hp:play", { t: video.currentTime }); });
    video.addEventListener("pause", render);
    video.addEventListener("progress", render);
    video.addEventListener("durationchange", () => { range.max = video.duration || 0; durEl.textContent = fmt(video.duration); });
    video.addEventListener("error", () => toast("⚠ Видео не воспроизводится в этом браузере", 6000));
    $$("[data-hp-play]").forEach((b) => b.addEventListener("click", (e) => { e.stopPropagation(); toggle(); }));
    $(".hp-screen").addEventListener("click", (e) => { if (!e.target.closest("button")) toggle(); });
    $$("[data-hp-skip]").forEach((b) => b.addEventListener("click", () => seek(video.currentTime + Number(b.dataset.hpSkip))));
    range.addEventListener("input", () => seek(Number(range.value)));
    $("[data-hp-fs]")?.addEventListener("click", () => (document.fullscreenElement ? document.exitFullscreen() : root.requestFullscreen?.()));
    root.addEventListener("keydown", (e) => {
      if (e.target.closest("input,select,textarea")) return;
      if (e.key === " ") { e.preventDefault(); toggle(); }
      if (e.key === "ArrowRight") seek(video.currentTime + 5);
      if (e.key === "ArrowLeft") seek(video.currentTime - 5);
    });
    $$("[data-hp-open]").forEach((b) => b.addEventListener("click", (e) => {
      e.stopPropagation();
      const pop = $(`[data-hp-pop="${b.dataset.hpOpen}"]`), open = !pop.classList.contains("open");
      $$(".hp-pop").forEach((p) => p.classList.remove("open"));
      pop.classList.toggle("open", open);
    }));
    document.addEventListener("click", (e) => { if (!root.contains(e.target)) $$(".hp-pop").forEach((p) => p.classList.remove("open")); });
    const list = (name, items, onPick) => {
      const box = $(`[data-hp-list="${name}"]`);
      box.innerHTML = items.map((it, i) => `<button class="hp-opt${it.on ? " on" : ""}" data-i="${i}"><b>${esc(it.label)}</b>${it.small ? `<small>${esc(it.small)}</small>` : ""}</button>`).join("");
      box.querySelectorAll("button").forEach((b) => b.addEventListener("click", () => {
        box.querySelectorAll("button").forEach((x) => x.classList.toggle("on", x === b));
        onPick(items[+b.dataset.i]);
      }));
      $(`[data-hp-m="${name}"]`)?.removeAttribute("hidden");
    };
    $$("[data-hp-rate]").forEach((b) => b.addEventListener("click", () => {
      $$("[data-hp-rate]").forEach((x) => x.classList.toggle("on", x === b));
      video.playbackRate = Number(b.dataset.hpRate);
    }));
    $$("[data-hp-subsize]").forEach((b) => b.addEventListener("click", () => {
      $$("[data-hp-subsize]").forEach((x) => x.classList.toggle("on", x === b));
      sub.dataset.size = b.dataset.hpSubsize;
    }));

    // ---------- subtitles: <track> in hidden mode, cues drawn into .hp-sub ----------
    const subtitles = async (subs) => {
      const tracks = [];
      for (const s of subs) {
        try {
          const { body } = await get(s.uri, "text");
          const pl = parseMedia(body, s.uri);
          if (!pl.segs.length) continue;
          const el = document.createElement("track");
          Object.assign(el, { kind: "subtitles", label: s.name, srclang: s.lang, src: pl.segs[0].uri });
          video.append(el);
          el.track.mode = "disabled";
          el.track.addEventListener("cuechange", () => {
            const cues = [...(el.track.activeCues || [])];
            sub.replaceChildren(...cues.flatMap((c, i) => (i ? [document.createElement("br"), c.getCueAsHTML()] : [c.getCueAsHTML()])));
            sub.hidden = !cues.length;
          });
          tracks.push({ label: s.name, small: s.forced ? "только надписи" : s.lang, track: el.track });
        } catch (e) { /* a broken subtitle track is skipped */ }
      }
      if (!tracks.length) return;
      const items = [{ label: "Выкл", on: true, track: null }, ...tracks];
      list("subs", items, (it) => {
        items.forEach((x) => x.track && (x.track.mode = x === it ? "hidden" : "disabled"));
        sub.hidden = true;
        $("[data-hp-subs-label]").textContent = it.track ? it.label : "выкл";
      });
    };

    // ---------- MSE ----------
    const mse = async () => {
      const { body } = await get(cfg.hls, "text");
      const m = parseMaster(body, new URL(cfg.hls, location.href).href);
      // the buffer is opened with the highest level of the ladder; lower ones fit into it
      const vcodec = m.variants[m.variants.length - 1]?.codecs.find((c) => c.startsWith("avc") || c.startsWith("hvc") || c.startsWith("vp")) || "avc1.42c01e";
      const vmime = `video/mp4; codecs="${vcodec}"`, amime = 'audio/mp4; codecs="mp4a.40.2"';
      if (!m.variants.length || !MediaSource.isTypeSupported(vmime)) return false;
      [...video.querySelectorAll("source")].forEach((s) => s.remove());
      const ms = new MediaSource();
      video.src = URL.createObjectURL(ms);
      await new Promise((r) => ms.addEventListener("sourceopen", r, { once: true }));
      const vt = new Track(ms, vmime), at = m.audio.length ? new Track(ms, amime) : null;
      const media = {};
      const load = async (uri) => (media[uri] ||= get(uri, "text").then(({ body }) => parseMedia(body, uri)));
      let est = 0, auto = true, vi = 0;
      const pick = () => {
        if (!auto) return vi;
        const cap = (root.clientHeight || 360) * (window.devicePixelRatio || 1) * 1.5;
        let best = 0;
        m.variants.forEach((v, i) => { if (est && v.bw < est * 0.8 && v.h <= Math.max(cap, m.variants[0].h)) best = i; });
        return best;
      };
      const setVariant = async (i) => {
        const pl = await load(m.variants[i].uri);
        if (vt.pl === pl) return;
        vi = i;
        vt.use(pl);
        if (auto) $("[data-hp-q-label]").textContent = "Авто · " + m.variants[i].h + "p";
      };
      await setVariant(0);
      if (at) at.use(await load((m.audio.find((a) => a.def) || m.audio[0]).uri));
      ms.duration = vt.pl.total;

      const pump = async (t) => {
        if (t.busy || !t.pl) return;
        t.busy = true;
        try {
          for (;;) {
            const now = video.currentTime;
            if (t.sb.buffered.length && now - t.sb.buffered.start(0) > BEHIND + AHEAD) await t.wait(() => t.sb.remove(0, now - BEHIND));
            const end = t.end(now);
            if (end - now >= AHEAD) break;
            const i = t.pl.segs.findIndex((s) => s.start + s.dur > end + 0.05);
            if (i < 0) { t.done = true; break; }
            if (t === vt) await setVariant(pick());
            if (t.needInit) { const { body } = await get(t.pl.init, "bin"); await t.wait(() => t.sb.appendBuffer(body)); t.needInit = false; }
            const seg = t.pl.segs[i];
            const { body, ms: took } = await get(seg.uri, "bin");
            if (t === vt) { const rate = (body.byteLength * 8) / (took / 1000); est = est ? est * 0.7 + rate * 0.3 : rate; }
            await t.wait(() => t.sb.appendBuffer(body));
          }
        } catch (e) {
          if (ms.readyState === "open") toast("⚠ Сегмент не загрузился, пробуем снова…", 3000);
          setTimeout(() => pumpAll(), 3000);
        } finally { t.busy = false; }
        if (vt.done && (!at || at.done) && ms.readyState === "open" && !vt.sb.updating && !(at && at.sb.updating)) {
          try { ms.endOfStream(); } catch (e) { /* already ended */ }
        }
      };
      const pumpAll = () => { pump(vt); if (at) pump(at); };
      video.addEventListener("timeupdate", pumpAll);
      video.addEventListener("seeking", () => { vt.done = false; if (at) at.done = false; pumpAll(); });

      list("q", [{ label: "Авто", small: "", on: true, auto: true }, ...m.variants.map((v, i) => ({ label: v.h + "p", small: v.h >= 720 ? "HD" : "", i })).reverse()], (it) => {
        auto = !!it.auto;
        $("[data-hp-q-label]").textContent = auto ? "Авто · " + m.variants[vi].h + "p" : it.label;
        if (!auto) {
          // a manual choice shows from the next segment: what is buffered beyond it is dropped,
          // and so is what is behind it, or seeking back would show the old quality
          setVariant(it.i).then(async () => {
            while (vt.busy) await new Promise((r) => setTimeout(r, 50));
            const now = video.currentTime, seg = vt.pl.segs.find((x) => x.start + x.dur > now);
            if (seg && vt.sb.buffered.length) await vt.wait(() => vt.sb.remove(seg.start + seg.dur, Infinity));
            if (seg && seg.start > 0 && vt.sb.buffered.length) await vt.wait(() => vt.sb.remove(0, seg.start));
            pumpAll();
          });
        }
        toast(`Качество: ${auto ? "авто" : it.label}`);
      });
      $("[data-hp-qbox]").hidden = false;
      if (at && m.audio.length > 1) {
        list("audio", m.audio.map((a, i) => ({ label: a.name, small: a.lang, on: a === (m.audio.find((x) => x.def) || m.audio[0]), a })), async (it) => {
          $("[data-hp-audio-label]").textContent = it.label;
          at.use(await load(it.a.uri));
          while (at.busy) await new Promise((r) => setTimeout(r, 50));
          if (at.sb.buffered.length) await at.wait(() => at.sb.remove(0, Infinity));
          pumpAll();
          toast(`🔊 <b>${esc(it.label)}</b>`);
        });
      }
      subtitles(m.subs);
      if (cfg.start) video.currentTime = cfg.start;
      pumpAll();
      return true;
    };

    const native = () => {
      [...video.querySelectorAll("source")].forEach((s) => s.remove());
      video.src = cfg.hls;
      video.addEventListener("loadedmetadata", () => {
        const at = video.audioTracks;
        if (at && at.length > 1) list("audio", [...at].map((a) => ({ label: a.label || a.language, on: a.enabled, a })), (it) => { [...at].forEach((a) => (a.enabled = a === it.a)); $("[data-hp-audio-label]").textContent = it.label; });
        if (cfg.start) video.currentTime = cfg.start;
      }, { once: true });
    };

    const start = async () => {
      if (cfg.hls && window.MediaSource) {
        try { if (await mse()) return; } catch (e) { toast("⚠ Поток не открылся, пробуем файл", 3000); }
      }
      if (cfg.hls && video.canPlayType("application/vnd.apple.mpegurl")) return native();
      if (cfg.start) video.addEventListener("loadedmetadata", () => (video.currentTime = cfg.start), { once: true });
      video.load();
    };
    start().then(() => { if (cfg.start) toast(cfg.resumed ? `▶ Продолжаем с ${fmt(cfg.start)}` : `▶ С ${fmt(cfg.start)}`); });
    render();
    root.hp = { seek, play: () => video.play(), pause: () => video.pause(), cfg, get t() { return video.currentTime; } };
  }

  document.querySelectorAll(".hp[data-hp]").forEach((el) => { if (!el.dataset.hpReady) { el.dataset.hpReady = "1"; init(el); } });
})();
