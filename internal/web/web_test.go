package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/mail"
	"bunshinjutsu/internal/media"
	"bunshinjutsu/internal/seed"
	"bunshinjutsu/internal/store"
)

// chanMailer hands sent messages to the test (sendMail is asynchronous).
type chanMailer chan mail.Message

func (c chanMailer) Send(m mail.Message) error { c <- m; return nil }

type env struct {
	t    *testing.T
	ts   *httptest.Server
	st   *store.Store
	mail chanMailer
	root string
	srv  *Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	auth.Iterations = 1000
	root := t.TempDir()
	cfg := config.Default()
	cfg.FFmpeg = media.Bypass // tests put a fake transcoder in where they need one
	cfg.Root = root
	st, err := store.Open(cfg.DBDir(), store.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Load(st); err != nil {
		t.Fatal(err)
	}
	m := make(chanMailer, 10)
	srv, err := New(cfg, st, m)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	srv.cfg.BaseURL = ts.URL
	t.Cleanup(func() { ts.Close(); st.Close() })
	return &env{t: t, ts: ts, st: st, mail: m, root: root, srv: srv}
}

type client struct {
	e *env
	c *http.Client
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e, &http.Client{Jar: jar}}
}

func (c *client) get(path string) (int, string) {
	c.e.t.Helper()
	r, err := c.c.Get(c.e.ts.URL + path)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

var csrfRe = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

// post submits a form, taking the CSRF token from a page first.
func (c *client) post(path string, form url.Values) (int, string) {
	c.e.t.Helper()
	if form.Get("_csrf") == "" {
		_, page := c.get("/login")
		m := csrfRe.FindStringSubmatch(page)
		if m == nil {
			// signed-in users are redirected away from /login; any page has the logout form
			_, page = c.get("/")
			m = csrfRe.FindStringSubmatch(page)
		}
		if m == nil {
			c.e.t.Fatal("no csrf token found")
		}
		form.Set("_csrf", m[1])
	}
	r, err := c.c.PostForm(c.e.ts.URL+path, form)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func (e *env) nextMail() mail.Message {
	e.t.Helper()
	select {
	case m := <-e.mail:
		return m
	case <-time.After(2 * time.Second):
		e.t.Fatal("no mail sent")
	}
	return mail.Message{}
}

var tokenRe = regexp.MustCompile(`token=([A-Za-z0-9_-]+)`)

func (e *env) register(login, pw string) (*client, mail.Message) {
	e.t.Helper()
	c := e.client()
	code, body := c.post("/register", url.Values{"login": {login}, "email": {login + "@example.org"}, "password": {pw}, "password2": {pw}, "rules": {"1"}})
	if code != 200 || !strings.Contains(body, "Проверьте почту") {
		e.t.Fatalf("register %s: %d %s", login, code, body[:min(len(body), 300)])
	}
	return c, e.nextMail()
}

// admin registers an account and grants it the admin role in the store,
// as "bunshinjutsu user role" does: the web form never grants it.
func (e *env) admin(login string) *client {
	e.t.Helper()
	c, _ := e.register(login, login+"-password")
	u, _ := e.st.UserByLogin(login)
	u.Role = "admin"
	if err := e.st.PutUser(u); err != nil {
		e.t.Fatal(err)
	}
	return c
}

func TestCataloguePages(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	for _, p := range []string{
		"/", "/catalog/", "/catalog/?view=cards", "/catalog/?view=compact", "/dorama/", "/anime/?genre=драма&sort=rating",
		"/adapted-from-manga/", "/dorama/1-first-frost/", "/dorama/1-first-frost/?layout=alt",
		"/dorama/1-first-frost/season-1/", "/dorama/1-first-frost/season-1/episode-2",
		"/movie/27-lighthouse-at-map-s-edge/", "/login", "/register", "/forgot",
		"/poster/1-first-frost.svg", "/poster/1-first-frost.svg?wide=1&f=3", "/static/style.css", "/healthz",
	} {
		if code, body := c.get(p); code != 200 {
			t.Errorf("GET %s = %d %s", p, code, body[:min(len(body), 200)])
		}
	}
	for _, p := range []string{"/nope/", "/dorama/no-such/", "/dorama/1-first-frost/season-9/", "/dorama/1-first-frost/season-1/episode-999", "/admin-x/"} {
		if code, _ := c.get(p); code != 404 {
			t.Errorf("GET %s = %d, want 404", p, code)
		}
	}
	// wrong kind redirects to the canonical URL
	if code, body := c.get("/anime/1-first-frost/"); code != 200 || !strings.Contains(body, "Первый мороз") {
		t.Errorf("canonical redirect failed: %d", code)
	}
	_, body := c.get("/catalog/?q=мороз")
	if !strings.Contains(body, "1 тайтл") {
		t.Error("search by title failed")
	}
	_, body = c.get("/api/preview/1-first-frost")
	var pv map[string]any
	if json.Unmarshal([]byte(body), &pv) != nil || pv["title"] != "Первый мороз" {
		t.Errorf("preview: %s", body)
	}
}

func TestFilter(t *testing.T) {
	ts, _ := seed.Titles()
	f := parseFilter(url.Values{"kind": {"dorama"}, "genre": {"драма"}, "ymin": {"2015"}}, scope{})
	for _, x := range f.Apply(ts) {
		if x.Kind != store.KindDorama || x.Year < 2015 {
			t.Fatalf("filter leaked %+v", x.Slug)
		}
	}
	scoped := parseFilter(url.Values{"kind": {"movie"}}, scope{Kind: store.KindAnime})
	for _, x := range scoped.Apply(ts) {
		if x.Kind != store.KindAnime {
			t.Fatal("scope kind must win over query")
		}
	}

	// the ends of the year slider are open: "earlier" and "later" keep old and future titles
	old := []store.Title{{Slug: "silent", Year: 1922}, {Slug: "future", Year: yearMax + 1}}
	for q, want := range map[string]int{"": 2, "ymin=1980&ymax=2026": 2, "ymin=1981": 1, "ymax=2025": 1, "ymin=1990&ymax=2000": 0} {
		v, _ := url.ParseQuery(q)
		if got := len(parseFilter(v, scope{}).Apply(old)); got != want {
			t.Fatalf("%q: %d titles, want %d", q, got, want)
		}
	}
}

func TestAccountFlowAndModeration(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	sakura, confirmMail := e.register("sakura", "sakura-pass")
	ep := "/dorama/1-first-frost/season-1/episode-2"

	// CSRF: a post without the token is refused
	if code, _ := sakura.post("/comment", url.Values{"_csrf": {"forged-token-forged-token-forged!!"}, "thread": {"t1s1e2"}, "text": {"x"}}); code != 403 {
		t.Fatalf("forged csrf accepted: %d", code)
	}

	// unconfirmed e-mail: the comment goes to premoderation
	code, body := sakura.post("/comment", url.Values{"thread": {"t1s1e2"}, "back": {ep}, "text": {"<b>первый</b> комментарий"}})
	if code != 200 || !strings.Contains(body, "на премодерацию") || !strings.Contains(body, "&lt;b&gt;первый") {
		t.Fatalf("premod comment: %d", code)
	}
	if _, g := e.client().get(ep); strings.Contains(g, "первый") {
		t.Fatal("guest sees a pending comment")
	}
	if code, _ := sakura.get("/admin/"); code != 403 {
		t.Fatalf("user reached admin: %d", code)
	}

	// staff approves it
	pending := e.st.Pending()
	if len(pending) != 1 {
		t.Fatalf("pending = %d", len(pending))
	}
	if code, body := boss.get("/admin/moderation"); code != 200 || !strings.Contains(body, "первый") {
		t.Fatalf("moderation page: %d", code)
	}
	boss.post("/admin/moderation/"+itoa(pending[0].ID), url.Values{"action": {"approve"}})
	if _, g := e.client().get(ep); !strings.Contains(g, "первый") {
		t.Fatal("approved comment not visible")
	}

	// confirm e-mail → verified, comments publish immediately
	tok := tokenRe.FindStringSubmatch(confirmMail.Text)[1]
	if code, _ := sakura.get("/confirm?token=" + tok); code != 200 {
		t.Fatalf("confirm form: %d", code)
	}
	sakura.post("/confirm", url.Values{"token": {tok}})
	if code, _ := sakura.get("/confirm?token=" + tok); code != 410 {
		t.Fatal("confirm token reusable")
	}
	u, _ := e.st.UserByLogin("sakura")
	if !u.Verified || u.Role != "verified" {
		t.Fatalf("after confirm: %+v", u)
	}
	_, body = sakura.post("/comment", url.Values{"thread": {"t1s1e2"}, "back": {ep}, "text": {"второй"}})
	if !strings.Contains(body, "Комментарий опубликован") {
		t.Fatal("verified comment was not published")
	}

	// comments on a thread that does not exist are rejected
	if code, _ := sakura.post("/comment", url.Values{"thread": {"t1s1e999"}, "text": {"x"}}); code != 400 {
		t.Fatalf("bad thread: %d", code)
	}

	// password reset kills existing sessions
	e.client().post("/forgot", url.Values{"email": {"sakura@example.org"}})
	reset := e.nextMail()
	rt := tokenRe.FindStringSubmatch(reset.Text)[1]
	anon := e.client()
	anon.post("/reset", url.Values{"token": {rt}, "password": {"new-password-1"}, "password2": {"new-password-1"}})
	if code, _ := sakura.get("/account"); code != 200 { // follows redirect to /login
		t.Fatal(code)
	}
	if _, body := sakura.get("/account"); !strings.Contains(body, "Вход") {
		t.Fatal("old session survived a password reset")
	}
	if code, _ := anon.post("/login", url.Values{"login": {"sakura"}, "password": {"sakura-pass"}}); code != 401 {
		t.Fatalf("old password still works: %d", code)
	}
	if code, body := anon.post("/login", url.Values{"login": {"SAKURA@example.org"}, "password": {"new-password-1"}}); code != 200 || !strings.Contains(body, "Вы вошли") {
		t.Fatalf("login with new password: %d", code)
	}

	// unknown e-mail: same answer, no mail
	e.client().post("/forgot", url.Values{"email": {"ghost@example.org"}})
	select {
	case m := <-e.mail:
		t.Fatalf("mail sent to unknown address %s", m.To)
	case <-time.After(100 * time.Millisecond):
	}

	// roles: admin promotes, user cannot
	if code, _ := anon.post("/admin/users/1", url.Values{"role": {"admin"}}); code != 403 {
		t.Fatalf("user changed a role: %d", code)
	}
	boss.post("/admin/users/"+itoa(u.ID), url.Values{"role": {"trusted"}})
	if u, _ = e.st.UserByLogin("sakura"); u.Role != "trusted" {
		t.Fatalf("role = %s", u.Role)
	}
	// ban ends sessions
	boss.post("/admin/users/"+itoa(u.ID), url.Values{"ban": {"1"}})
	if _, body := anon.get("/account"); !strings.Contains(body, "Вход") {
		t.Fatal("banned user still signed in")
	}
}

func TestMediaAccessLevel(t *testing.T) {
	e := newEnv(t)
	// title #8 has access level 2 in the demo data
	var locked store.Title
	for _, x := range e.st.Titles() {
		if x.Access == 2 && len(x.Seasons) > 0 {
			locked = x
			break
		}
	}
	dir := filepath.Join(e.root, "media", locked.Slug, "s1e1")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("not really a video"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("x"), 0o644)

	guest := e.client()
	if code, _ := guest.get("/media/" + locked.Slug + "/s1e1/video.mp4"); code != 403 {
		t.Fatalf("guest got locked media: %d", code)
	}
	if _, page := guest.get(titleURL(locked) + "season-1/episode-1"); !strings.Contains(page, "Требуется уровень допуска 2") || strings.Contains(page, "<video") {
		t.Fatal("locked player not shown")
	}
	admin := e.admin("root")
	if code, body := admin.get("/media/" + locked.Slug + "/s1e1/video.mp4"); code != 200 || body != "not really a video" {
		t.Fatalf("admin media: %d", code)
	}
	if _, page := admin.get(titleURL(locked) + "season-1/episode-1"); !strings.Contains(page, "<video") {
		t.Fatal("video element missing")
	}
	for _, p := range []string{"/s1e1/secret.txt", "/../../db/journal.log", `/s1e1\..\..\x.mp4`} {
		if code, _ := admin.get("/media/" + locked.Slug + p); code != 404 && code != 400 {
			t.Errorf("GET media%s = %d", p, code)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
