package web

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// saveSite posts the "Site" form: fields, then files (field -> file bytes).
func (c *client) saveSite(fields map[string]string, files map[string][]byte) (int, string) {
	c.e.t.Helper()
	_, page := c.get("/")
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("_csrf", csrfRe.FindStringSubmatch(page)[1])
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for k, v := range files {
		fw, _ := mw.CreateFormFile(k, k+".bin")
		fw.Write(v)
	}
	mw.Close()
	r, err := c.c.Post(c.e.ts.URL+"/admin/site", mw.FormDataContentType(), &b)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer r.Body.Close()
	out, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(out)
}

func testPNG(w, h int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

var siteBase = map[string]string{"skin": "strict", "theme": "auto"}

func with(m map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

// TestSiteSettings: only an admin changes the site's look; name, colors, files, link preview
// and the style lock reach every page and the e-mails (SITE_RND).
func TestSiteSettings(t *testing.T) {
	e := newEnv(t)
	guest := e.client()
	_, home := guest.get("/")
	for _, want := range []string{"<title>Новинки каталога — BunshinJutsu</title>", `Bunshin<b>Jutsu</b>`, `property="og:site_name" content="BunshinJutsu"`,
		`name="twitter:card" content="summary"`, `href="/site/icon.svg?v=d9534f"`, `data-set-skin`} {
		if !strings.Contains(home, want) {
			t.Fatalf("default home lacks %s", want)
		}
	}
	if strings.Contains(home, "<style>") || strings.Contains(home, "og:image") {
		t.Fatal("defaults need no overrides")
	}

	mod := e.admin("mod")
	u, _ := e.st.UserByLogin("mod")
	u.Role = "moderator"
	e.st.PutUser(u)
	if code, _ := mod.get("/admin/site"); code != http.StatusForbidden {
		t.Fatalf("moderator GET: %d", code)
	}
	if code, _ := mod.saveSite(with(siteBase, "name", "Hacked"), nil); code != http.StatusForbidden || e.st.Site().Name != "" {
		t.Fatalf("moderator POST: %d", code)
	}

	boss := e.admin("boss")
	for _, c := range []struct {
		fields map[string]string
		files  map[string][]byte
		want   string
	}{
		{with(siteBase, "accent_strict_on", "1", "accent_strict", "red;}body{display:none"), nil, "#rrggbb"},
		{with(siteBase, "skin", "neon"), nil, "Стиль"},
		{siteBase, map[string][]byte{"logo": []byte("not a picture")}, "Логотип: не тот формат"},
		{siteBase, map[string][]byte{"og_image": testPNG(100, 100)}, "от 200 до 4096"},
		{siteBase, map[string][]byte{"favicon": testJPEG(32, 32)}, "Значок вкладки: не тот формат"},
		{siteBase, map[string][]byte{"logo": []byte(`<html><script>alert(1)</script></html>`)}, "не тот формат"},
	} {
		code, body := boss.saveSite(with(c.fields, "name", "Kept"), c.files)
		if code != http.StatusUnprocessableEntity || !strings.Contains(body, c.want) || !strings.Contains(body, `value="Kept"`) {
			t.Fatalf("%v: %d, want %q", c.fields, code, c.want)
		}
	}
	if e.st.Site().Name != "" {
		t.Fatal("a rejected form must not save")
	}

	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`)
	code, _ := boss.saveSite(with(siteBase, "name", "КиноКлуб", "highlight", "Клуб", "tagline", "Только хорошее кино.",
		"description", "Каталог хорошего кино.", "accent_strict_on", "1", "accent_strict", "#FFD700", "accent_retro_dark_on", "1",
		"accent_retro_dark", "#204080", "theme", "light", "skin", "retro", "lock", "1"),
		map[string][]byte{"logo": svg, "favicon": testPNG(64, 64), "og_image": testPNG(1200, 630)})
	if code != http.StatusOK || e.st.Site().Name != "КиноКлуб" {
		t.Fatalf("save: %d %+v", code, e.st.Site())
	}
	x := e.st.Site()
	if x.Logo == "" || x.Favicon == "" || x.OGImage == "" || !strings.HasSuffix(x.Logo, ".svg") || !strings.HasSuffix(x.OGImage, ".jpg") {
		t.Fatalf("files: %+v", x)
	}

	_, home = guest.get("/")
	for _, want := range []string{
		"<title>Новинки каталога — КиноКлуб</title>", `Кино<b>Клуб</b>`, "Только хорошее кино.",
		`name="description" content="Каталог хорошего кино."`,
		// yellow gets dark ink and a 15 % darker shade; the retro dark accent white ink
		`:root[data-skin="strict"][data-theme]{--accent:#ffd700;--accent-2:#d8b600;--accent-ink:#17120d}`,
		`:root[data-skin="retro"][data-theme="dark"]{--accent:#204080;--accent-2:#1b366c;--accent-ink:#fff}`,
		`data-skin="retro" data-theme="light" data-site-theme="light" data-lock`,
		`<img class="logo-img" src="/site/` + x.Logo + `"`, `<link rel="icon" href="/site/` + x.Favicon + `">`,
		`property="og:image" content="` + e.ts.URL + "/site/" + x.OGImage + `"`, `name="twitter:card" content="summary_large_image"`,
	} {
		if !strings.Contains(home, want) {
			t.Fatalf("home lacks %s", want)
		}
	}
	if strings.Contains(home, "data-set-skin") || strings.Contains(home, `data-seg="skin"`) {
		t.Fatal("a locked style shows no switches")
	}

	// the setting's own description and type; the file responses
	ti := e.st.Titles()[0]
	_, page := guest.get(titleURL(ti))
	if !strings.Contains(page, `property="og:type" content="video.`) || !strings.Contains(page, `property="og:url" content="`+e.ts.URL+titleURL(ti)+`"`) ||
		!strings.Contains(page, `property="og:description" content="`+template_escape(pageDesc(ti.Description))+`"`) {
		t.Fatal("setting page: og:type, og:url or og:description")
	}
	r, _ := http.Get(e.ts.URL + "/site/" + x.Logo)
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") ||
		r.Header.Get("Set-Cookie") != "" {
		t.Fatalf("logo: %d %v", r.StatusCode, r.Header)
	}
	r.Body.Close()
	if r, _ := http.Get(e.ts.URL + "/site/..%2Fdb%2Fjournal.log"); r.StatusCode != 404 {
		t.Fatalf("a path outside the site files: %d", r.StatusCode)
	}
	if r, _ := http.Get(e.ts.URL + "/favicon.ico"); r.Request.URL.Path != "/site/"+x.Favicon {
		t.Fatalf("favicon.ico -> %s", r.Request.URL.Path)
	}

	// e-mails carry the name
	guest.post("/forgot", url.Values{"email": {"boss@example.org"}})
	if m := e.nextMail(); !strings.HasSuffix(m.Subject, "— КиноКлуб") {
		t.Fatalf("subject %q", m.Subject)
	}

	// replacing and removing files deletes the old ones; back to the mockup defaults
	old := x.OGImage
	code, _ = boss.saveSite(siteBase, map[string][]byte{"og_image": testPNG(400, 400)})
	if code != 200 || e.st.Site().OGImage == old || exists(filepath.Join(e.root, "site", old)) {
		t.Fatalf("replace: %d %+v", code, e.st.Site())
	}
	boss.saveSite(with(siteBase, "logo_del", "1", "favicon_del", "1", "og_image_del", "1"), nil)
	if x := e.st.Site(); x.Name != "" || x.Logo != "" || x.Favicon != "" || x.OGImage != "" || x.AccentStrict != "" || x.Lock {
		t.Fatalf("reset: %+v", x)
	}
	if left, _ := os.ReadDir(filepath.Join(e.root, "site")); len(left) != 0 {
		t.Fatalf("files left: %v", left)
	}
	_, home = guest.get("/")
	if !strings.Contains(home, "— BunshinJutsu</title>") || strings.Contains(home, "<style>") || !strings.Contains(home, "data-set-skin") {
		t.Fatal("back to the defaults")
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

var htmlEsc = regexp.MustCompile(`[&<>"']`)

// template_escape mirrors html/template for attribute text.
func template_escape(s string) string {
	return htmlEsc.ReplaceAllStringFunc(s, func(c string) string {
		return map[string]string{"&": "&amp;", "<": "&lt;", ">": "&gt;", `"`: "&#34;", "'": "&#39;"}[c]
	})
}
