// site.go: the "Site" admin section — name, logo, favicon, link preview, colors (SITE_RND).
// siteView is read by render for every page; files live in var/site and are served by serveSite.
package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// mockup defaults (SITE_RND §2)
const (
	defName      = "BunshinJutsu"
	defHighlight = "Jutsu"
	defTagline   = "Библиотека фильмов, сериалов и дорам."
	defStrict    = "#d9534f"
	defRetroL    = "#8b1e1e"
	defRetroD    = "#e0a13a"
)

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)
var siteFile = regexp.MustCompile(`^(logo|favicon|og)-[0-9a-f]{12}\.(png|jpg|svg)$`)

// siteView is what the layout shows; every field is ready to print.
type siteView struct {
	Name, Lead, Bold, Tagline, Desc string
	Logo, Favicon, OGImage          string // URLs; OGImage is absolute
	LogoOnly, Lock                  bool
	Skin, Theme                     string
	CSS                             template.CSS
}

func (s *Server) siteDir() string { return filepath.Join(s.cfg.Root, "site") }

func (s *Server) siteName() string { return cmpOr(s.st.Site().Name, defName) }

func (s *Server) siteView() siteView {
	x := s.st.Site()
	v := siteView{Name: cmpOr(x.Name, defName), Tagline: cmpOr(x.Tagline, defTagline), LogoOnly: x.LogoOnly && x.Logo != "",
		Skin: cmpOr(x.Skin, "strict"), Theme: cmpOr(x.Theme, "auto"), Lock: x.Lock}
	v.Desc = cmpOr(x.Description, v.Tagline)
	v.Lead = v.Name
	if h := cmpOr(x.Highlight, defHighlight); strings.HasSuffix(v.Name, h) {
		v.Lead, v.Bold = strings.TrimSuffix(v.Name, h), h
	}
	if x.Logo != "" {
		v.Logo = "/site/" + x.Logo
	}
	if x.Favicon != "" {
		v.Favicon = "/site/" + x.Favicon
	} else {
		v.Favicon = "/site/icon.svg?v=" + strings.TrimPrefix(cmpOr(x.AccentStrict, defStrict), "#")
	}
	if x.OGImage != "" {
		v.OGImage = s.cfg.BaseURL + "/site/" + x.OGImage
	}
	v.CSS = accentCSS(x)
	return v
}

// accentCSS overrides the mockup accents that the admin set (SITE_RND §4).
// Values are checked by hexColor before they are stored, and again here.
func accentCSS(x store.Site) template.CSS {
	var b strings.Builder
	for _, a := range [][2]string{
		{`:root[data-skin="strict"][data-theme]`, x.AccentStrict},
		{`:root[data-skin="retro"][data-theme="light"]`, x.AccentRetroLight},
		{`:root[data-skin="retro"][data-theme="dark"]`, x.AccentRetroDark},
	} {
		if !hexColor.MatchString(a[1]) {
			continue
		}
		fmt.Fprintf(&b, "%s{--accent:%s;--accent-2:%s;--accent-ink:%s}", a[0], a[1], darker(a[1]), inkFor(a[1]))
	}
	return template.CSS(b.String())
}

func rgb(c string) (r, g, b float64) {
	n, _ := strconv.ParseUint(c[1:], 16, 32)
	return float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n & 255)
}

// darker is the same color 15 % darker (pressed buttons, borders).
func darker(c string) string {
	r, g, b := rgb(c)
	return fmt.Sprintf("#%02x%02x%02x", int(r*.85), int(g*.85), int(b*.85))
}

// inkFor picks the text color on the accent by its relative luminance.
func inkFor(c string) string {
	r, g, b := rgb(c)
	lin := func(v float64) float64 {
		v /= 255
		if v <= .03928 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	if .2126*lin(r)+.7152*lin(g)+.0722*lin(b) > .45 {
		return "#17120d"
	}
	return "#fff"
}

// pageDesc trims a description to 200 characters at a word boundary.
func pageDesc(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= 200 {
		return s
	}
	r := []rune(s)[:199]
	if i := strings.LastIndex(string(r), " "); i > 100 {
		return string(r)[:i] + "…"
	}
	return string(r) + "…"
}

func ogKind(t *store.Title) string {
	if t.Kind == store.KindMovie {
		return "video.movie"
	}
	return "video.tv_show"
}

// ---------- files ----------

// siteKinds: what each upload accepts (SITE_RND §3).
var siteKinds = map[string]struct {
	field   string
	max     int64
	svg     bool
	formats []string
	minSide int
	maxSide int
}{
	"logo":    {"logo", 512 << 10, true, []string{"png", "jpeg", "gif"}, 1, 1024},
	"favicon": {"favicon", 256 << 10, true, []string{"png"}, 1, 1024},
	"og":      {"og_image", 4 << 20, false, []string{"png", "jpeg"}, 200, 4096},
}

var errSiteFile = errors.New("bad site file")

// isSVG accepts a document whose root element is <svg>.
func isSVG(raw []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		if el, ok := tok.(xml.StartElement); ok {
			return el.Name.Local == "svg"
		}
	}
}

// readSiteFile checks an uploaded file and returns what to write: raster is re-encoded.
func readSiteFile(kind string, f multipart.File) ([]byte, string, error) {
	k := siteKinds[kind]
	raw, err := io.ReadAll(io.LimitReader(f, k.max+1))
	if err != nil || int64(len(raw)) > k.max {
		return nil, "", fmt.Errorf("%w: больше %d КБ", errSiteFile, k.max>>10)
	}
	if k.svg && isSVG(raw) {
		return raw, "svg", nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	ok := err == nil
	if ok {
		ok = false
		for _, f := range k.formats {
			ok = ok || f == format
		}
	}
	if !ok {
		return nil, "", fmt.Errorf("%w: не тот формат", errSiteFile)
	}
	if cfg.Width < k.minSide || cfg.Height < k.minSide || cfg.Width > k.maxSide || cfg.Height > k.maxSide {
		return nil, "", fmt.Errorf("%w: стороны — от %d до %d px", errSiteFile, k.minSide, k.maxSide)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("%w: файл повреждён", errSiteFile)
	}
	var out bytes.Buffer // only pixels reach the disk
	if kind == "og" {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 88})
		return out.Bytes(), "jpg", err
	}
	err = png.Encode(&out, img)
	return out.Bytes(), "png", err
}

func (s *Server) writeSiteFile(kind string, data []byte, ext string) (string, error) {
	sum := sha256.Sum256(data)
	name := kind + "-" + hex.EncodeToString(sum[:])[:12] + "." + ext
	if err := os.MkdirAll(s.siteDir(), 0o755); err != nil {
		return "", err
	}
	return name, writeFileAtomic(filepath.Join(s.siteDir(), name), data)
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// serveSite serves GET /site/{file}: uploaded files and the generated icon.
func (s *Server) serveSite(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	h := w.Header()
	if name == "icon.svg" { // the mockup sign on the strict accent
		h.Set("Content-Type", "image/svg+xml")
		h.Set("Cache-Control", "public, max-age=300")
		if r.URL.Query().Has("v") {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		c := cmpOr(s.st.Site().AccentStrict, defStrict)
		fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512"><rect width="512" height="512" rx="96" fill="%s"/><path d="M196 150l180 106-180 106z" fill="%s"/></svg>`, c, inkFor(c))
		return
	}
	if !siteFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.siteDir(), name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	switch filepath.Ext(name) {
	case ".svg":
		h.Set("Content-Type", "image/svg+xml")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	case ".png":
		h.Set("Content-Type", "image/png")
	default:
		h.Set("Content-Type", "image/jpeg")
	}
	h.Set("Cache-Control", "public, max-age=31536000, immutable") // the name changes with the content
	var mod time.Time
	if st, err := f.Stat(); err == nil {
		mod = st.ModTime()
	}
	http.ServeContent(w, r, "", mod, f)
}

// ---------- admin ----------

type siteForm struct {
	S                      store.Site
	Logo, Favicon, OG      string // current file URLs
	Strict, RetroL, RetroD string // color inputs (a default when unset)
}

func (s *Server) requireSite(w http.ResponseWriter, r *http.Request) *Viewer {
	v := s.requireStaff(w, r)
	if v != nil && !v.Can(perm.SiteSettings) {
		s.forbidden(w, r, "Облик сайта меняет администратор.")
		return nil
	}
	return v
}

func (s *Server) siteFormOf(x store.Site) *siteForm {
	f := &siteForm{S: x, Strict: cmpOr(x.AccentStrict, defStrict), RetroL: cmpOr(x.AccentRetroLight, defRetroL), RetroD: cmpOr(x.AccentRetroDark, defRetroD)}
	cur := s.st.Site() // files: what is saved, not what was posted
	for _, p := range [][2]*string{{&f.Logo, &cur.Logo}, {&f.Favicon, &cur.Favicon}, {&f.OG, &cur.OGImage}} {
		if *p[1] != "" {
			*p[0] = "/site/" + *p[1]
		}
	}
	return f
}

func (s *Server) adminSite(w http.ResponseWriter, r *http.Request) {
	v := s.requireSite(w, r)
	if v == nil {
		return
	}
	s.adminPage(w, r, v, "site", "Сайт", &adminData{Site: s.siteFormOf(s.st.Site())})
}

// adminSiteSave handles POST /admin/site (multipart; the CSRF middleware checks the token).
func (s *Server) adminSiteSave(w http.ResponseWriter, r *http.Request) {
	v := s.requireSite(w, r)
	if v == nil {
		return
	}
	cur := s.st.Site()
	x := cur
	val := func(k string, n int) string { return trim(strings.TrimSpace(r.PostFormValue(k)), n) }
	x.Name, x.Highlight, x.Tagline, x.Description = val("name", 60), val("highlight", 30), val("tagline", 200), val("description", 300)
	if x.Name == defName {
		x.Name = ""
	}
	x.LogoOnly, x.Lock = r.PostFormValue("logo_only") == "1", r.PostFormValue("lock") == "1"
	fail := func(msg string) {
		s.adminPage(w, r, v, "site", "Сайт", &adminData{Site: s.siteFormOf(x), Error: msg, Status: http.StatusUnprocessableEntity})
	}
	for _, a := range []struct {
		dst   *string
		field string
	}{{&x.AccentStrict, "accent_strict"}, {&x.AccentRetroLight, "accent_retro_light"}, {&x.AccentRetroDark, "accent_retro_dark"}} {
		*a.dst = ""
		if r.PostFormValue(a.field+"_on") == "1" {
			c := strings.ToLower(r.PostFormValue(a.field))
			if !hexColor.MatchString(c) {
				fail("Цвет — в виде #rrggbb.")
				return
			}
			*a.dst = c
		}
	}
	switch x.Skin = r.PostFormValue("skin"); x.Skin {
	case "strict", "retro":
	default:
		fail("Стиль — строгий или ретро.")
		return
	}
	switch x.Theme = r.PostFormValue("theme"); x.Theme {
	case "auto", "dark", "light":
	default:
		fail("Тема — как в системе, тёмная или светлая.")
		return
	}
	if x.Skin == "strict" {
		x.Skin = ""
	}
	if x.Theme == "auto" {
		x.Theme = ""
	}
	for _, k := range []struct {
		kind string
		dst  *string
		del  string
	}{{"logo", &x.Logo, "logo_del"}, {"favicon", &x.Favicon, "favicon_del"}, {"og", &x.OGImage, "og_image_del"}} {
		if r.PostFormValue(k.del) == "1" {
			*k.dst = ""
		}
		file, _, err := r.FormFile(siteKinds[k.kind].field)
		if errors.Is(err, http.ErrMissingFile) {
			continue
		}
		if err != nil {
			fail("Файл не прочитан: попробуйте ещё раз.")
			return
		}
		data, ext, err := readSiteFile(k.kind, file)
		file.Close()
		if err != nil {
			fail(siteKindLabel[k.kind] + strings.TrimPrefix(err.Error(), errSiteFile.Error()) + ".")
			return
		}
		name, err := s.writeSiteFile(k.kind, data, ext)
		if err != nil {
			http.Error(w, "internal error", 500)
			return
		}
		*k.dst = name
	}
	if err := s.st.PutSite(x, v.ID()); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	for _, old := range []string{cur.Logo, cur.Favicon, cur.OGImage} { // replaced or removed files
		if old != "" && old != x.Logo && old != x.Favicon && old != x.OGImage {
			os.Remove(filepath.Join(s.siteDir(), old))
		}
	}
	redirect(w, r, "/admin/site?m=saved")
}

var siteKindLabel = map[string]string{"logo": "Логотип", "favicon": "Значок вкладки", "og": "Картинка для ссылок"}
