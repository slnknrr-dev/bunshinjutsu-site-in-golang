package web

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/media"
	"bunshinjutsu/internal/seed"
	"bunshinjutsu/internal/store"
)

// bigSite fills a base with n titles and their references on top of the seed:
// 2n people, n/10 studios, 4n characters, n dubs, n credits, n/2 members with
// 20 finished episodes and 5 forum topics each (BACKLOG "not checked" 4).
func bigSite(tb testing.TB, n int) (*Server, *httptest.Server, *store.Store) {
	tb.Helper()
	auth.Iterations = 1000
	cfg := config.Default()
	cfg.FFmpeg, cfg.Root = media.Bypass, tb.TempDir()
	st, err := store.Open(cfg.DBDir(), store.Options{NoSync: true})
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := seed.Load(st); err != nil {
		tb.Fatal(err)
	}
	base := st.Titles()
	must := func(err error) {
		if err != nil {
			tb.Fatal(err)
		}
	}
	studios := max(n/10, 1)
	for i := range studios {
		must(st.PutStudio(store.Studio{Slug: fmt.Sprintf("big-studio-%d", i), Name: fmt.Sprintf("Студия %d", i), Kind: "studio", Hue: i % 360}))
	}
	for i := range 2 * n {
		roles := []string{store.RoleActor}
		if i%5 == 0 {
			roles = []string{store.RoleDirector, store.RoleWriter}
		}
		must(st.PutPerson(store.Person{Slug: fmt.Sprintf("big-person-%d", i), Name: fmt.Sprintf("Персона %d", i), Roles: roles, Hue: i % 360}))
	}
	person := func(i int) string { return fmt.Sprintf("big-person-%d", i%(2*n)) }
	month := time.Now().Add(-24 * time.Hour)
	for i := range n {
		t := base[i%len(base)]
		t.ID, t.Slug, t.Title, t.Draft, t.Access, t.Version = 0, fmt.Sprintf("big-%d", i), fmt.Sprintf("Тайтл %d", i), false, 0, 0
		t, err := st.PutTitle(t)
		must(err)
		must(st.PutCredits(store.Credits{TitleID: t.ID, Director: person(i * 5), Writer: person(i*5 + 5), Studio: fmt.Sprintf("big-studio-%d", i%studios)}))
		var cast []store.DubVoice
		for c := range 4 {
			slug := fmt.Sprintf("big-char-%d-%d", i, c)
			must(st.PutCharacter(store.Character{Slug: slug, Name: fmt.Sprintf("Персонаж %d-%d", i, c), TitleID: t.ID, Original: person(i*4 + c)}))
			cast = append(cast, store.DubVoice{Person: person(i*4 + c + 1), Character: slug})
		}
		_, err = st.PutDub(store.Dub{TitleID: t.ID, Studio: fmt.Sprintf("big-studio-%d", (i+1)%studios), Kind: "dub", Cast: cast})
		must(err)
	}
	titles := st.Titles()
	sec := st.Sections()[0]
	for i := range n / 2 {
		u, err := st.CreateUser(store.User{Login: fmt.Sprintf("member%d", i), Email: fmt.Sprintf("m%d@example.org", i), Role: "verified", Verified: true})
		must(err)
		for j := range 20 {
			t := titles[(i+j)%len(titles)]
			_, err := st.SaveWatch(store.Watch{UserID: u.ID, TitleID: t.ID, S: 1, E: 1, Pos: 100, Dur: 100, Done: month})
			must(err)
		}
		for j := range 5 {
			_, _, err := st.NewTopic(store.Topic{SectionID: sec.ID, UserID: u.ID, Title: fmt.Sprintf("Тема %d-%d", i, j)}, "текст")
			must(err)
		}
	}
	srv, err := New(cfg, st, make(chanMailer, 100))
	if err != nil {
		tb.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	tb.Cleanup(func() { ts.Close(); st.Close() })
	return srv, ts, st
}

func bigN() int {
	if n, err := strconv.Atoi(os.Getenv("BUNSHIN_BIG")); err == nil && n > 0 {
		return n
	}
	return 1000
}

// BenchmarkLarge times guest pages and the award check on a big base:
//
//	BUNSHIN_BIG=5000 go test ./internal/web -run '^$' -bench Large -benchtime 20x
func BenchmarkLarge(b *testing.B) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	srv, ts, st := bigSite(b, bigN())
	big1, _ := st.TitleBySlug("big-1")
	u, _ := st.UserByLogin("member0")
	get := func(b *testing.B, path string) {
		for b.Loop() {
			r, err := http.Get(ts.URL + path)
			if err != nil {
				b.Fatal(err)
			}
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
			if r.StatusCode != 200 {
				b.Fatalf("%s: %d", path, r.StatusCode)
			}
		}
	}
	for _, c := range []struct{ name, path string }{
		{"home", "/"},
		{"catalog", "/catalog/"},
		{"search-text", "/search?q=" + url.QueryEscape("персона 1")},
		{"search-key", "/search?q=" + url.QueryEscape(`режиссёр:"Персона 10"`)},
		{"suggest", "/api/suggest?q=" + url.QueryEscape("перс")},
		{"person", "/p/big-person-10"},
		{"studio", "/studio/big-studio-1"},
		{"setting", titleURL(big1)},
		{"profile", "/u/member0"},
	} {
		b.Run(c.name, func(b *testing.B) { get(b, c.path) })
	}
	b.Run("refs-rebuild", func(b *testing.B) { // once per change of titles, references or votes
		for b.Loop() {
			srv.buildRefs()
		}
	})
	b.Run("vote-rebuild", func(b *testing.B) { // a vote moves only the ratings
		t := st.Titles()[0]
		for i := 0; b.Loop(); i++ {
			st.SetVote(store.Vote{UserID: u.ID, TitleID: t.ID, Score: 1 + i%10})
			srv.refsBase()
		}
	})
	b.Run("award-check", func(b *testing.B) { // runs after every POST of a signed-in member
		for b.Loop() {
			srv.checkAwards(u.ID)
		}
	})
}
