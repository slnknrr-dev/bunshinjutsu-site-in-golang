package relay_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/mail"
	"bunshinjutsu/internal/relay"
	"bunshinjutsu/internal/seed"
	"bunshinjutsu/internal/store"
	"bunshinjutsu/internal/web"
)

type site struct {
	url   string
	root  string
	st    *store.Store
	media atomic.Int64 // /media requests that reached the site
}

// newSite runs a real site with the demo catalogue.
func newSite(t *testing.T) *site {
	t.Helper()
	cfg := config.Default()
	cfg.FFmpeg = "bypass"
	cfg.Root = t.TempDir()
	st, err := store.Open(cfg.DBDir(), store.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Load(st); err != nil {
		t.Fatal(err)
	}
	srv, err := web.New(cfg, st, mail.Outbox{Dir: cfg.OutboxDir()})
	if err != nil {
		t.Fatal(err)
	}
	s := &site{root: cfg.Root, st: st}
	h := srv.Handler()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/media/") {
			s.media.Add(1)
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { ts.Close(); st.Close() })
	s.url = ts.URL
	return s
}

func (s *site) file(t *testing.T, slug, rel, body string) {
	t.Helper()
	p := filepath.Join(s.root, "media", slug, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fetch(t *testing.T, url string, h ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(h); i += 2 {
		req.Header.Set(h[i], h[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(b)
}

// TestCacheKeepsPublicFiles: a public file is fetched once, then served from disk with Range,
// in the site's media layout; a file behind an access level, a draft's file and pages are never kept (CLI_RND §4).
func TestCacheKeepsPublicFiles(t *testing.T) {
	s := newSite(t)
	var open, locked, draft store.Title
	for _, x := range s.st.Titles() {
		switch {
		case x.Access == 0 && !x.Draft && open.ID == 0:
			open = x
		case x.Access == 0 && !x.Draft && locked.ID == 0:
			locked = x
		case x.Access == 0 && !x.Draft && draft.ID == 0:
			draft = x
		}
	}
	locked.Access = 2
	draft.Draft = true
	for _, x := range []store.Title{locked, draft} {
		if _, err := s.st.PutTitle(x); err != nil {
			t.Fatal(err)
		}
	}
	s.file(t, open.Slug, "film/video.mp4", "0123456789")
	s.file(t, locked.Slug, "film/video.mp4", "secret")
	s.file(t, draft.Slug, "film/video.mp4", "draft")

	dir := t.TempDir()
	p, err := relay.NewProxy([]string{s.url}, "")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := relay.NewCache(p, dir)
	ps := httptest.NewServer(p)
	defer ps.Close()

	u := ps.URL + "/media/" + open.Slug + "/film/video.mp4"
	res, body := fetch(t, u)
	if res.StatusCode != 200 || body != "0123456789" || res.Header.Get("X-Bunshin-Cache") != "miss" || res.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("miss: %d %q %q", res.StatusCode, body, res.Header.Get("X-Bunshin-Cache"))
	}
	if b, err := os.ReadFile(filepath.Join(dir, "media", open.Slug, "film", "video.mp4")); err != nil || string(b) != "0123456789" {
		t.Fatalf("layout: %q %v", b, err)
	}
	res, body = fetch(t, u, "Range", "bytes=2-5")
	if res.StatusCode != 206 || body != "2345" || res.Header.Get("X-Bunshin-Cache") != "hit" {
		t.Fatalf("range hit: %d %q", res.StatusCode, body)
	}
	if n := s.media.Load(); n != 1 {
		t.Fatalf("the site got %d media requests", n)
	}

	for _, x := range []store.Title{locked, draft} {
		res, body := fetch(t, ps.URL+"/media/"+x.Slug+"/film/video.mp4")
		if res.StatusCode == 200 || strings.Contains(body, "secret") || strings.Contains(body, "draft") || res.Header.Get("X-Bunshin-Cache") != "" {
			t.Fatalf("%s: %d %q", x.Slug, res.StatusCode, body)
		}
		if _, err := os.Stat(filepath.Join(dir, "media", x.Slug)); err == nil {
			t.Fatalf("%s reached the disk", x.Slug)
		}
	}

	// staff watch the draft through the mirror: they get it, the disk does not
	boss, err := s.st.CreateUser(store.User{Login: "boss", Email: "boss@example.org", Role: "admin", Verified: true})
	if err != nil {
		t.Fatal(err)
	}
	tok, hash := auth.NewToken()
	s.st.PutSession(store.Session{Hash: hash, UserID: boss.ID, Expires: time.Now().Add(time.Hour)})
	if res, body := fetch(t, ps.URL+"/media/"+draft.Slug+"/film/video.mp4", "Cookie", "sid="+tok); res.StatusCode != 200 || body != "draft" || res.Header.Get("X-Bunshin-Cache") != "" {
		t.Fatalf("staff draft: %d %q", res.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(dir, "media", draft.Slug)); err == nil {
		t.Fatal("a draft seen by staff reached the disk")
	}

	res, _ = fetch(t, ps.URL+"/poster/"+open.Slug+".svg?wide=1&f=3")
	if res.Header.Get("X-Bunshin-Cache") != "miss" {
		t.Fatal("a poster is not kept")
	}
	if res, _ = fetch(t, ps.URL+"/poster/"+open.Slug+".svg?wide=1&f=3"); res.Header.Get("X-Bunshin-Cache") != "hit" || res.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatal("a poster is not served from disk")
	}
	if res, body := fetch(t, ps.URL+"/"); res.StatusCode != 200 || res.Header.Get("X-Bunshin-Cache") != "" || !strings.Contains(body, "BunshinJutsu") {
		t.Fatal("a page went through the cache")
	}
	for _, bad := range []string{"/media/../db/journal.log", "/media/a\\b", "/", "/catalog/", "/media/x/a?b=1"} {
		path, q, _ := strings.Cut(bad, "?")
		if f, ok := c.File(path, q); ok {
			t.Fatalf("%s kept as %s", bad, f)
		}
	}
}

// TestCacheOneDownload: visitors asking for the same missing file at once cause one request to the site.
func TestCacheOneDownload(t *testing.T) {
	s := newSite(t)
	slug := s.st.Titles()[0].Slug
	if s.st.Titles()[0].Access != 0 || s.st.Titles()[0].Draft {
		t.Skip("the first demo title is not public")
	}
	s.file(t, slug, "s1e1/seg.m4s", strings.Repeat("x", 4<<20))
	p, _ := relay.NewProxy([]string{s.url}, "")
	relay.NewCache(p, t.TempDir())
	ps := httptest.NewServer(p)
	defer ps.Close()
	var wg sync.WaitGroup
	var bad atomic.Int64
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, body := fetch(t, ps.URL+"/media/"+slug+"/s1e1/seg.m4s"); res.StatusCode != 200 || len(body) != 4<<20 {
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	if bad.Load() != 0 || s.media.Load() != 1 {
		t.Fatalf("bad answers %d, site requests %d", bad.Load(), s.media.Load())
	}
}
