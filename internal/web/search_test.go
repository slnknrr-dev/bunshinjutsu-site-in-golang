package web

import (
	"encoding/json"
	"html"
	"net/url"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

func TestParseQuery(t *testing.T) {
	q := parseQuery(`  Мороз режиссёр:"Ким Хан Соль" ЖАНР:Драма цвет:синий год:2019 сэйю:""  `)
	if q.Text != `мороз цвет:синий` { // an empty quoted value is dropped together with its key
		t.Fatalf("text: %q", q.Text)
	}
	if q.F["director"] != "ким хан соль" || q.F["genre"] != "драма" || q.F["year"] != "2019" {
		t.Fatalf("filters: %v", q.F)
	}
	if _, ok := q.F["seiyu"]; ok {
		t.Fatal("an empty value must not become a filter")
	}
	if !strings.Contains(q.Text, "цвет:синий") || !strings.HasPrefix(q.Text, "мороз") {
		t.Fatalf("unknown key must stay in the text: %q", q.Text)
	}
	if parseQuery("Ёлка").Text != "елка" {
		t.Fatal("ё must fold to е")
	}
	if got := withoutKey(`мороз режиссер:"Ким" жанр:драма`, "director"); got != "мороз жанр:драма" {
		t.Fatalf("withoutKey: %q", got)
	}
}

func searchURL(q, tab string) string {
	return "/search?" + url.Values{"q": {q}, "type": {tab}}.Encode()
}

func TestSearchPage(t *testing.T) {
	e := newEnv(t)
	c := e.client()

	// pick a title with a dub and check that every key finds it
	var ti store.Title
	for _, x := range e.st.Titles() {
		if len(e.st.Dubs(x.ID)) > 0 && e.st.CreditsOf(x.ID).Author != "" {
			ti = x
			break
		}
	}
	cr := e.st.CreditsOf(ti.ID)
	name := func(slug string) string { p, _ := e.st.Person(slug); return p.Name }
	dub := e.st.Dubs(ti.ID)[0]
	st, _ := e.st.Studio(dub.Studio)
	ch := e.st.CharactersOf(ti.ID)[0]
	orig := `актёр`
	if animated(ti.Kind) {
		orig = `сэйю`
	}
	for _, q := range []string{
		`режиссёр:"` + name(cr.Director) + `"`,
		`автор:"` + name(cr.Author) + `"`,
		`композитор:"` + name(cr.Composer) + `"`,
		`озвучка:"` + st.Name + `"`,
		`озвучка:"` + name(dub.Cast[0].Person) + `"`,
		`персонаж:"` + ch.Name + `"`,
		orig + `:"` + name(ch.Original) + `"`,
		`год:` + itoa(int64(ti.Year)) + ` ` + strings.ToUpper(ti.Title),
	} {
		_, body := c.get(searchURL(q, "titles"))
		if !strings.Contains(body, titleURL(ti)) {
			t.Errorf("%s: title not found", q)
		}
	}

	// filters narrow the result; a contradiction gives nothing
	_, body := c.get(searchURL(`режиссёр:"`+name(cr.Director)+`" год:1800`, "titles"))
	if !strings.Contains(body, "Ничего не найдено") {
		t.Error("impossible year still found something")
	}

	// people tab with a role
	_, body = c.get(searchURL(name(cr.Director), "people") + "&role=director")
	if !strings.Contains(body, "/p/"+cr.Director) {
		t.Error("director not found on the people tab")
	}
	// chips: removing a filter keeps the rest of the query
	_, body = c.get(searchURL(`мороз жанр:Драма`, "all"))
	body = html.UnescapeString(body)
	if !strings.Contains(body, "Жанр: Драма ✕") || !strings.Contains(body, searchURL("мороз", "all")) {
		t.Error("filter chip missing")
	}
	// studios and characters by name
	if _, body = c.get(searchURL(st.Name, "studios")); !strings.Contains(body, "/studio/"+st.Slug) {
		t.Error("studio not found")
	}
	if _, body = c.get(searchURL(ch.Name, "characters")); !strings.Contains(body, "/c/"+ch.Slug) {
		t.Error("character not found")
	}

	// drafts are not searchable for guests
	draft := ti
	draft.Draft = true
	e.st.PutTitle(draft)
	if _, body = c.get(searchURL(`режиссёр:"`+name(cr.Director)+`"`, "titles")); strings.Contains(body, titleURL(ti)) {
		t.Error("draft found by a guest")
	}

	// header suggestions group people and studios too
	_, body = c.get("/api/suggest?q=" + url.QueryEscape(st.Name))
	var sg struct {
		Groups []suggestGroup `json:"groups"`
	}
	if err := json.Unmarshal([]byte(body), &sg); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range sg.Groups {
		found = found || g.Label == "Студии"
	}
	if !found {
		t.Errorf("no studios in suggestions: %s", body)
	}
}

// TestHasFold: has matches what fold + Contains matched (case, ё, any position).
func TestHasFold(t *testing.T) {
	for _, s := range []string{"Ёжик в тумане", "ЁЛКА", "Spirited Away", "Сэйю: Мэгуми Хаясибара", "", "ё", "аааб"} {
		for _, sub := range []string{"еж", "ёж", "елка", "away", "AWAY", "мэгуми", "е", "ааб", "туманы", "x"} {
			sub := fold(sub)
			if got, want := has(s, sub), sub != "" && strings.Contains(fold(s), sub); got != want {
				t.Fatalf("has(%q, %q) = %v, want %v", s, sub, got, want)
			}
		}
	}
}

// TestRefsCacheFollowsChanges: the cached reference set is rebuilt after any write,
// and a draft reaches only the viewers who may see it (BACKLOG §8).
func TestRefsCacheFollowsChanges(t *testing.T) {
	e := newEnv(t)
	guest := e.client()
	q := "/search?q=" + url.QueryEscape("Кэшева")
	if _, body := guest.get(q); strings.Contains(body, "Анна Кэшева") {
		t.Fatal("not created yet")
	}
	if err := e.st.PutPerson(store.Person{Slug: "anna-kesheva", Name: "Анна Кэшева", Roles: []string{store.RoleActor}}); err != nil {
		t.Fatal(err)
	}
	if _, body := guest.get(q); !strings.Contains(body, "Анна Кэшева") {
		t.Fatal("a new person is not found: stale cache")
	}

	alice := e.verified("alice")
	u, _ := e.st.UserByLogin("alice")
	base := e.st.Titles()[0]
	base.ID, base.Slug, base.Title, base.Draft, base.CreatedBy, base.Version = 0, "cache-draft", "Черновик Кэша", true, u.ID, 0
	if _, err := e.st.PutTitle(base); err != nil {
		t.Fatal(err)
	}
	dq := "/search?q=" + url.QueryEscape("черновик кэша")
	if _, body := guest.get(dq); strings.Contains(body, "Черновик Кэша") {
		t.Fatal("a guest sees a draft")
	}
	if _, body := alice.get(dq); !strings.Contains(body, "Черновик Кэша") {
		t.Fatal("the creator does not see her draft")
	}
	if _, body := guest.get(dq); strings.Contains(body, "Черновик Кэша") {
		t.Fatal("the creator's view leaked into the shared cache")
	}

	// a vote refreshes the ratings and reuses the rest of the base
	seen := e.srv.refsBase()
	id := seen.list[0].ID
	if err := e.st.SetVote(store.Vote{UserID: u.ID, TitleID: id, Score: 1}); err != nil {
		t.Fatal(err)
	}
	now := e.srv.refsBase()
	if now.titles[id].Ratings == seen.titles[id].Ratings {
		t.Fatal("a vote did not reach the cached rating")
	}
	if &now.peopleList[0] != &seen.peopleList[0] {
		t.Fatal("a vote rebuilt the whole reference set")
	}
}
