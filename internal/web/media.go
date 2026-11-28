package web

import (
	"fmt"
	"html"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"bunshinjutsu/internal/store"
)

// ---------- generated posters (placeholder art until real images are uploaded) ----------

func (s *Server) poster(w http.ResponseWriter, r *http.Request) {
	slug, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	frame, _ := strconv.Atoi(q.Get("f"))
	if s.picRedirect(w, r, store.PicTitle, slug, q.Has("wide"), frame) {
		return
	}
	title, orig, year, hue := slug, "", 0, 200
	if t, ok := s.st.TitleBySlug(slug); ok {
		title, orig, year, hue = t.Title, t.Orig, t.Year, t.Hue
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(posterSVG(title, orig, year, hue, q.Has("wide"), frame%24)))
}

func posterSVG(title, orig string, year, hue int, wide bool, frame int) string {
	h := hue + frame*25
	w, hh := 300.0, 450.0
	maxLine, fs := 13, 30.0
	if wide {
		w, hh, maxLine, fs = 640, 360, 22, 38
	}
	var lines []string
	for _, wd := range strings.Fields(title) {
		if n := len(lines); n > 0 && len([]rune(lines[n-1]+" "+wd)) <= maxLine {
			lines[n-1] += " " + wd
		} else {
			lines = append(lines, wd)
		}
	}
	y0 := hh - 60 - float64(len(lines)-1)*fs*1.1
	sunX, sunY, sunR := 210.0, 130.0, 110.0
	if wide {
		y0 = hh - 40 - float64(len(lines)-1)*fs*1.1
		sunX, sunY, sunR = 120+float64(frame)*120, 110, 90
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g" width="%g" height="%g">`, w, hh, w, hh)
	fmt.Fprintf(&b, `<defs><linearGradient id="g" x1="0" y1="0" x2="0.4" y2="1"><stop offset="0" stop-color="hsl(%d,55%%,58%%)"/><stop offset="0.55" stop-color="hsl(%d,45%%,32%%)"/><stop offset="1" stop-color="hsl(%d,50%%,12%%)"/></linearGradient>`, h, h+30, h+60)
	fmt.Fprintf(&b, `<radialGradient id="s"><stop offset="0" stop-color="hsl(%d,90%%,85%%)" stop-opacity=".95"/><stop offset="1" stop-color="hsl(%d,90%%,70%%)" stop-opacity="0"/></radialGradient></defs>`, h+40, h+40)
	b.WriteString(`<rect width="100%" height="100%" fill="url(#g)"/>`)
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="url(#s)"/>`, sunX, sunY, sunR)
	fmt.Fprintf(&b, `<path d="M0 %g L%g %g L%g %g L%g %g L%g %g L%g %g L%g %g L0 %gZ" fill="hsl(%d,40%%,16%%)" opacity=".8"/>`,
		hh*.62, w*.18, hh*.48, w*.35, hh*.58, w*.55, hh*.42, w*.78, hh*.56, w, hh*.46, w, hh, hh, h+50)
	fmt.Fprintf(&b, `<path d="M0 %g L%g %g L%g %g L%g %g L%g %g L%g %g L0 %gZ" fill="hsl(%d,45%%,9%%)" opacity=".9"/>`,
		hh*.75, w*.25, hh*.66, w*.5, hh*.74, w*.72, hh*.64, w, hh*.72, w, hh, hh, h+70)
	fmt.Fprintf(&b, `<g font-family="Georgia, serif" font-weight="700" fill="#fff" font-size="%g" text-anchor="middle">`, fs)
	for i, l := range lines {
		fmt.Fprintf(&b, `<text x="%g" y="%g">%s</text>`, w/2, y0+float64(i)*fs*1.1, html.EscapeString(l))
	}
	b.WriteString(`</g>`)
	if !wide && year > 0 {
		o := []rune(strings.ToUpper(orig))
		if len(o) > 26 {
			o = o[:26]
		}
		fmt.Fprintf(&b, `<text x="%g" y="%g" font-family="Arial" font-size="13" fill="#fff" opacity=".7" text-anchor="middle" letter-spacing="3">%d · %s</text>`, w/2, hh-24, year, html.EscapeString(string(o)))
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// ---------- video files ----------
//
// Media layout (produced by the upcoming transcoder, or placed by hand):
//
//	<root>/media/<slug>/<part>/master.m3u8   HLS (part = film | s1e2)
//	<root>/media/<slug>/<part>/…            renditions, segments, .vtt
//	<root>/media/<slug>/<part>/video.mp4    progressive fallback

var mediaTypes = map[string]string{
	".m3u8": "application/vnd.apple.mpegurl",
	".ts":   "video/mp2t",
	".m4s":  "video/iso.segment",
	".mp4":  "video/mp4",
	".m4a":  "audio/mp4",
	".webm": "video/webm",
	".vtt":  "text/vtt; charset=utf-8",
}

// serveMedia enforces the title's access level before serving any file.
func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	t, ok := s.st.TitleBySlug(r.PathValue("slug"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !viewerOf(r).Sees(&t) {
		http.NotFound(w, r)
		return
	}
	if !viewerOf(r).CanView(&t) {
		http.Error(w, "нужен уровень допуска "+strconv.Itoa(t.Access), http.StatusForbidden)
		return
	}
	rel := path.Clean("/" + r.PathValue("path"))
	ctype, ok := mediaTypes[path.Ext(rel)]
	// "\" and ":" would let a Windows path escape the media root
	if !ok || strings.ContainsAny(rel, `\:`) {
		http.NotFound(w, r)
		return
	}
	if part, file, ok := strings.Cut(strings.TrimPrefix(rel, "/"), "/"); ok && file == "master.m3u8" {
		s.lazyFill(t, part) // the first view makes the deferred qualities (VIDEO_RND §4)
	}
	full := filepath.Join(s.media, t.Slug, filepath.FromSlash(rel))
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	// only what a guest may watch is public: a cache mirror keeps nothing else (CLI_RND §4)
	if t.Access == 0 && !t.Draft {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	http.ServeContent(w, r, "", st.ModTime(), f) // supports Range requests
}

// mediaPart is "film" or "s<season>e<episode>".
func mediaPart(season, episode int) string {
	if season == 0 {
		return "film"
	}
	return fmt.Sprintf("s%de%d", season, episode)
}

type videoSrc struct {
	HLS, MP4, WebM, Poster string
}

// findVideo reports which files exist for a title part.
func (s *Server) findVideo(slug string, season, episode int) (v videoSrc, ok bool) {
	part := mediaPart(season, episode)
	dir := filepath.Join(s.media, slug, part)
	base := "/media/" + slug + "/" + part + "/"
	if _, err := os.Stat(filepath.Join(dir, "master.m3u8")); err == nil {
		v.HLS, ok = base+"master.m3u8", true
	}
	if _, err := os.Stat(filepath.Join(dir, "video.mp4")); err == nil {
		v.MP4, ok = base+"video.mp4", true
	}
	if _, err := os.Stat(filepath.Join(dir, "video.webm")); err == nil {
		v.WebM, ok = base+"video.webm", true
	}
	return v, ok
}
