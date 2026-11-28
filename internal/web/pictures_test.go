package web

import (
	"bytes"
	"image"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

// savePics posts the pictures form of kind/slug: fields, then files (field -> files).
func (c *client) savePics(path string, fields map[string]string, files map[string][][]byte) (int, string) {
	c.e.t.Helper()
	_, page := c.get("/")
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("_csrf", csrfRe.FindStringSubmatch(page)[1])
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for k, list := range files {
		for i, v := range list {
			fw, _ := mw.CreateFormFile(k, k+string(rune('a'+i))+".png")
			fw.Write(v)
		}
	}
	mw.Close()
	r, err := c.c.Post(c.e.ts.URL+path, mw.FormDataContentType(), &b)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer r.Body.Close()
	out, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(out)
}

// noFollow returns where a GET redirects (or "" with the status when it does not).
func noFollow(t *testing.T, url string) (int, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return r.StatusCode, r.Header.Get("Location")
}

// TestPictures: staff upload a poster, stills and a photo; the generated addresses redirect to
// them, the credit shows, removing brings the SVG back and deletes the files (PICTURES_RND §6).
func TestPictures(t *testing.T) {
	e := newEnv(t)
	ti := e.st.Titles()[0]
	person := e.st.People()[0]
	form := "/admin/pictures/title/" + ti.Slug

	member := e.verified("viewer")
	if code, _ := member.get(form); code != http.StatusForbidden {
		t.Fatalf("member GET: %d", code)
	}
	if code, _ := member.savePics(form, nil, map[string][][]byte{"main": {testPNG(300, 450)}}); code != http.StatusForbidden {
		t.Fatalf("member POST: %d", code)
	}
	if _, ok := e.st.Picture(store.PicTitle, ti.Slug); ok {
		t.Fatal("a refused form must not save")
	}

	mod := e.admin("mod")
	e.setRole("mod", "moderator")
	if code, _ := mod.get("/admin/pictures/title/nope"); code != http.StatusNotFound {
		t.Fatalf("unknown title: %d", code)
	}
	if code, _ := mod.get("/admin/pictures/user/" + ti.Slug); code != http.StatusNotFound {
		t.Fatalf("unknown kind: %d", code)
	}
	if code, body := mod.savePics(form, nil, map[string][][]byte{"main": {[]byte("<html></html>")}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Постер: нужен PNG") {
		t.Fatalf("bad poster: %d", code)
	}
	seven := [][]byte{testPNG(160, 90), testPNG(161, 90), testPNG(162, 90), testPNG(163, 90), testPNG(164, 90), testPNG(165, 90), testPNG(166, 90)}
	if code, body := mod.savePics(form, nil, map[string][][]byte{"stills": seven}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "не больше 6") {
		t.Fatalf("seven stills: %d", code)
	}

	// the poster is shrunk into 600 × 900; three stills; a credit
	code, _ := mod.savePics(form, map[string]string{"credit": "Wikimedia Commons, общественное достояние"},
		map[string][][]byte{"main": {testPNG(1200, 1800)}, "stills": {testPNG(1920, 1080), testPNG(800, 600), testPNG(640, 360)}})
	p, _ := e.st.Picture(store.PicTitle, ti.Slug)
	if code != http.StatusOK || p.Main == "" || len(p.Stills) != 3 || p.Credit == "" {
		t.Fatalf("save: %d %+v", code, p)
	}
	code, loc := noFollow(t, e.ts.URL+"/poster/"+ti.Slug+".svg")
	if code != http.StatusFound || loc != "/pics/"+p.Main {
		t.Fatalf("poster: %d %s", code, loc)
	}
	if _, loc := noFollow(t, e.ts.URL+"/poster/"+ti.Slug+".svg?wide=1&f=4"); loc != "/pics/"+p.Stills[1] {
		t.Fatalf("still 4 → %s, want the second (cycling)", loc)
	}
	if _, loc := noFollow(t, e.ts.URL+"/poster/"+ti.Slug+".svg?wide=1&f=-3"); loc != "/pics/"+p.Stills[0] {
		t.Fatalf("negative frame → %s", loc)
	}
	r, _ := http.Get(e.ts.URL + "/pics/" + p.Main)
	img, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") || r.Header.Get("Set-Cookie") != "" {
		t.Fatalf("file: %d %v", r.StatusCode, r.Header)
	}
	if w, h := jpegSize(t, img); w != 600 || h != 900 {
		t.Fatalf("poster %dx%d, want 600x900", w, h)
	}
	for _, bad := range []string{"/pics/..%2Fdb%2Fjournal.log", "/pics/0123456789ab.png", "/pics/zzzzzzzzzzzz.jpg"} {
		if r, _ := http.Get(e.ts.URL + bad); r.StatusCode != 404 {
			t.Fatalf("%s: %d", bad, r.StatusCode)
		}
	}
	_, page := e.client().get(titleURL(ti))
	if !strings.Contains(page, "Картинки: Wikimedia Commons, общественное достояние") || !strings.Contains(page, `property="og:image" content="`+e.ts.URL+"/pics/"+p.Main+`"`) {
		t.Fatal("setting page: credit or og:image")
	}
	if strings.Contains(page, "/admin/pictures/") {
		t.Fatal("a guest sees no pictures link")
	}
	if _, page := mod.get(titleURL(ti)); !strings.Contains(page, `href="/admin/pictures/title/`+ti.Slug+`"`) {
		t.Fatal("staff see the pictures link")
	}

	// a person photo
	pform := "/admin/pictures/person/" + person.Slug
	if code, _ := mod.savePics(pform, map[string]string{"credit": "Commons"}, map[string][][]byte{"main": {testPNG(400, 500)}}); code != 200 {
		t.Fatalf("photo: %d", code)
	}
	pp, _ := e.st.Picture(store.PicPerson, person.Slug)
	if _, loc := noFollow(t, e.ts.URL+"/img/person/"+person.Slug+".svg"); loc != "/pics/"+pp.Main {
		t.Fatalf("photo → %s", loc)
	}
	if _, page := e.client().get("/p/" + person.Slug); !strings.Contains(page, "Фото: Commons") {
		t.Fatal("person page: credit")
	}

	// without a poster the first still stands in
	old := append([]string{p.Main}, p.Stills...)
	mod.savePics(form, map[string]string{"main_del": "1"}, nil)
	if _, loc := noFollow(t, e.ts.URL+"/poster/"+ti.Slug+".svg"); loc != "/pics/"+p.Stills[0] {
		t.Fatalf("no poster → %s, want the first still", loc)
	}

	// removing everything: SVG again, files gone
	mod.savePics(form, map[string]string{"still_del_0": "1", "still_del_1": "1", "still_del_2": "1"}, nil)
	mod.savePics(pform, map[string]string{"main_del": "1"}, nil)
	if _, ok := e.st.Picture(store.PicTitle, ti.Slug); ok {
		t.Fatal("an emptied record must be removed")
	}
	if code, _ := noFollow(t, e.ts.URL+"/poster/"+ti.Slug+".svg"); code != 200 {
		t.Fatalf("back to SVG: %d", code)
	}
	for _, f := range old {
		if exists(filepath.Join(e.root, "pics", f)) {
			t.Fatalf("%s left on disk", f)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(e.root, "pics")); len(left) != 0 {
		t.Fatalf("files left: %v", left)
	}
}

func jpegSize(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "jpeg" {
		t.Fatalf("not a jpeg: %v %s", err, format)
	}
	return cfg.Width, cfg.Height
}
