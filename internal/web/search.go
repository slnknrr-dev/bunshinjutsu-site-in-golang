package web

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"bunshinjutsu/internal/store"
)

// Search: free text plus key:value / key:"value with spaces" refinements.

// searchKeys maps a Russian key to a filter id; unknown keys stay in the text.
var searchKeys = map[string]string{
	"автор": "author", "режиссёр": "director", "режиссер": "director", "сценарист": "writer",
	"композитор": "composer", "продюсер": "producer", "актёр": "actor", "актер": "actor",
	"сэйю": "seiyu", "озвучка": "dub", "студия": "studio", "персонаж": "character",
	"жанр": "genre", "год": "year", "страна": "country", "тип": "kind",
}

// refineKeys is the order and labels of the "refine" chips.
var refineKeys = []struct{ Key, ID, Label string }{
	{"автор", "author", "Автор произведения"}, {"режиссёр", "director", "Режиссёр"}, {"сценарист", "writer", "Сценарист"},
	{"композитор", "composer", "Композитор"}, {"продюсер", "producer", "Продюсер"}, {"актёр", "actor", "Актёр"},
	{"сэйю", "seiyu", "Сэйю"}, {"озвучка", "dub", "Озвучка (студия или голос)"}, {"студия", "studio", "Студия"},
	{"персонаж", "character", "Персонаж"}, {"жанр", "genre", "Жанр"}, {"год", "year", "Год"},
	{"страна", "country", "Страна"}, {"тип", "kind", "Тип"},
}

var searchTokenRe = regexp.MustCompile(`([\p{L}]+):(?:"([^"]*)"|(\S+))`)

// fold makes comparisons case- and ё-insensitive.
func fold(s string) string { return strings.ReplaceAll(strings.ToLower(s), "ё", "е") }

func has(s, sub string) bool { return sub != "" && strings.Contains(fold(s), sub) }

type query struct {
	Text string            // folded free text
	F    map[string]string // filter id → folded value
	Show map[string]string // filter id → value as typed (for the chips)
}

func parseQuery(q string) query {
	out := query{F: map[string]string{}, Show: map[string]string{}}
	rest := searchTokenRe.ReplaceAllStringFunc(q, func(m string) string {
		sm := searchTokenRe.FindStringSubmatch(m)
		id, ok := searchKeys[strings.ToLower(sm[1])]
		if !ok {
			return m
		}
		val := sm[2]
		if val == "" {
			val = sm[3]
		}
		if val = strings.TrimSpace(val); val != "" {
			out.F[id], out.Show[id] = fold(val), val
		}
		return " "
	})
	out.Text = strings.Join(strings.Fields(fold(rest)), " ")
	return out
}

// withoutKey removes every token of a filter id from the raw query.
func withoutKey(q, id string) string {
	q = searchTokenRe.ReplaceAllStringFunc(q, func(m string) string {
		if searchKeys[strings.ToLower(searchTokenRe.FindStringSubmatch(m)[1])] == id {
			return " "
		}
		return m
	})
	return strings.Join(strings.Fields(q), " ")
}

func (x *refs) personName(slug string) string {
	p, ok := x.people[slug]
	if !ok {
		return ""
	}
	return p.Name + " " + p.Orig
}

func (x *refs) studioName(slug string) string { return x.studios[slug].Name }

func (x *refs) titleMatches(t *store.Title, q query) bool {
	f := q.F
	c := x.credits[t.ID]
	chars := x.charsOf[t.ID]
	dubs := x.dubsOf[t.ID]
	anyChar := func(ok func(store.Character) bool) bool { return slices.ContainsFunc(chars, ok) }
	checks := map[string]func(v string) bool{
		"author":   func(v string) bool { return has(x.personName(c.Author), v) },
		"director": func(v string) bool { return has(x.personName(c.Director), v) || has(t.Director, v) },
		"writer":   func(v string) bool { return has(x.personName(c.Writer), v) },
		"composer": func(v string) bool { return has(x.personName(c.Composer), v) },
		"producer": func(v string) bool { return has(x.personName(c.Producer), v) },
		"actor": func(v string) bool {
			return !animated(t.Kind) && (anyChar(func(ch store.Character) bool { return has(x.personName(ch.Original), v) }) ||
				slices.ContainsFunc(t.Cast, func(n string) bool { return has(n, v) }))
		},
		"seiyu": func(v string) bool {
			return animated(t.Kind) && anyChar(func(ch store.Character) bool { return has(x.personName(ch.Original), v) })
		},
		"dub": func(v string) bool {
			return slices.ContainsFunc(dubs, func(d store.Dub) bool {
				return has(x.studioName(d.Studio), v) || slices.ContainsFunc(d.Cast, func(vc store.DubVoice) bool { return has(x.personName(vc.Person), v) })
			})
		},
		"studio": func(v string) bool {
			return has(x.studioName(c.Studio), v) || slices.ContainsFunc(dubs, func(d store.Dub) bool { return has(x.studioName(d.Studio), v) })
		},
		"character": func(v string) bool { return anyChar(func(ch store.Character) bool { return has(ch.Name, v) }) },
		"genre": func(v string) bool {
			return slices.ContainsFunc(t.Genres, func(g string) bool { return strings.HasPrefix(fold(g), v) })
		},
		"year":    func(v string) bool { return strconv.Itoa(t.Year) == v },
		"country": func(v string) bool { return slices.ContainsFunc(t.Countries, func(s string) bool { return has(s, v) }) },
		"kind":    func(v string) bool { return has(kindLabel[t.Kind], v) || has(kindPlural[t.Kind], v) },
	}
	for id, v := range f {
		if !checks[id](v) {
			return false
		}
	}
	return q.Text == "" || has(t.Title, q.Text) || has(t.Orig, q.Text)
}

// ---------- page ----------

var searchTabs = []struct{ ID, Label string }{
	{"all", "Всё"}, {"titles", "Произведения"}, {"people", "Личности"}, {"characters", "Персонажи"}, {"studios", "Студии"},
}

type searchTab struct {
	ID, Label, Href string
	N               int
	On              bool
}

type filterChip struct{ Label, Value, Href string }

type charHit struct {
	C store.Character
	T store.Title
}

type searchData struct {
	Q, Tab, Role string
	Tabs         []searchTab
	Chips        []filterChip
	Refine       []struct{ Key, ID, Label string }
	Roles        []searchTab
	Titles       []store.Title
	People       []store.Person
	Chars        []charHit
	Studios      []store.Studio
	Empty        bool
}

// cap returns at most n items when the "all" tab is shown.
func capN[T any](all bool, xs []T, n int) []T {
	if all && len(xs) > n {
		return xs[:n]
	}
	return xs
}

type searchResult struct {
	titles  []store.Title
	people  []store.Person
	chars   []charHit
	studios []store.Studio
}

func (x *refs) search(q query, role string) searchResult {
	var r searchResult
	f, anyF := q.F, len(q.F) > 0
	matched := map[int64]bool{}
	for _, t := range x.titles {
		if x.titleMatches(&t, q) {
			r.titles = append(r.titles, t)
			matched[t.ID] = true
		}
	}
	slices.SortFunc(r.titles, func(a, b store.Title) int {
		return cmp.Or(cmp.Compare(b.Ratings.Site, a.Ratings.Site), cmp.Compare(a.ID, b.ID))
	})

	// people: by role (explicit or from the first person key) and name
	roleF := role
	if roleF == "" {
		for _, id := range []string{"author", "director", "writer", "composer", "producer", "actor", "seiyu"} {
			if f[id] != "" {
				roleF = id
				break
			}
		}
	}
	personQ := cmp.Or(q.Text, f[roleF], f["dub"])
	if roleF == "" && f["dub"] != "" {
		roleF = store.RoleDubber
	}
	for _, p := range x.people {
		if (roleF == "" || slices.Contains(p.Roles, roleF)) && (personQ == "" && !anyF || has(p.Name, personQ) || has(p.Orig, personQ)) {
			r.people = append(r.people, p)
		}
	}
	slices.SortFunc(r.people, func(a, b store.Person) int { return cmp.Compare(a.Name, b.Name) })

	// characters: by name, or those of the matched titles when only filters are set
	for _, c := range x.chars {
		t, visible := x.titles[c.TitleID]
		if !visible {
			continue
		}
		ok := false
		switch {
		case f["character"] != "":
			ok = has(c.Name, f["character"]) && matched[c.TitleID]
		case q.Text != "":
			ok = has(c.Name, q.Text)
		case anyF:
			ok = matched[c.TitleID]
		}
		if ok {
			r.chars = append(r.chars, charHit{c, t})
		}
	}
	slices.SortFunc(r.chars, func(a, b charHit) int {
		return cmp.Or(cmp.Compare(a.C.Name, b.C.Name), cmp.Compare(a.C.Slug, b.C.Slug))
	})

	// studios: by name, or the studios of the matched titles
	studioQ := cmp.Or(f["studio"], f["dub"], q.Text)
	for _, s := range x.studios {
		ok := !anyF && studioQ == ""
		if studioQ != "" {
			ok = has(s.Name, studioQ)
		} else if anyF {
			for id := range matched {
				ok = ok || x.credits[id].Studio == s.Slug
			}
		}
		if ok {
			r.studios = append(r.studios, s)
		}
	}
	slices.SortFunc(r.studios, func(a, b store.Studio) int { return cmp.Compare(a.Name, b.Name) })
	return r
}

func (s *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	raw := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(raw)) > 300 {
		raw = string([]rune(raw)[:300])
	}
	d := &searchData{Q: raw, Tab: r.URL.Query().Get("type"), Role: r.URL.Query().Get("role"), Refine: refineKeys}
	if !slices.ContainsFunc(searchTabs, func(t struct{ ID, Label string }) bool { return t.ID == d.Tab }) {
		d.Tab = "all"
	}
	if _, ok := personRole[d.Role]; !ok {
		d.Role = ""
	}
	q := parseQuery(raw)
	res := s.refs(v).search(q, d.Role)
	link := func(tab string, extra ...string) string {
		u := url.Values{"q": {raw}, "type": {tab}}
		for i := 0; i+1 < len(extra); i += 2 {
			u.Set(extra[i], extra[i+1])
		}
		return "/search?" + u.Encode()
	}
	counts := map[string]int{"titles": len(res.titles), "people": len(res.people), "characters": len(res.chars), "studios": len(res.studios)}
	for _, t := range searchTabs {
		d.Tabs = append(d.Tabs, searchTab{ID: t.ID, Label: t.Label, Href: link(t.ID), N: counts[t.ID], On: t.ID == d.Tab})
	}
	for _, k := range refineKeys {
		if _, ok := q.F[k.ID]; ok && !slices.ContainsFunc(d.Chips, func(c filterChip) bool { return c.Label == k.Label }) {
			d.Chips = append(d.Chips, filterChip{k.Label, q.Show[k.ID], "/search?" + url.Values{"q": {withoutKey(raw, k.ID)}, "type": {d.Tab}}.Encode()})
		}
	}
	if d.Tab == "people" {
		d.Roles = append(d.Roles, searchTab{Label: "любая", Href: link("people"), On: d.Role == ""})
		for _, rl := range store.PersonRoles {
			d.Roles = append(d.Roles, searchTab{ID: rl, Label: personRole[rl], Href: link("people", "role", rl), On: d.Role == rl})
		}
	}
	all := d.Tab == "all"
	show := func(tab string) bool { return all || d.Tab == tab }
	if show("titles") {
		d.Titles = capN(all, res.titles, 12)
	}
	if show("people") {
		d.People = capN(all, res.people, 8)
	}
	if show("characters") {
		d.Chars = capN(all, res.chars, 8)
	}
	if show("studios") {
		d.Studios = capN(all, res.studios, 8)
	}
	d.Empty = len(d.Titles)+len(d.People)+len(d.Chars)+len(d.Studios) == 0
	title := "Поиск"
	if raw != "" {
		title = "Поиск: " + raw
	}
	s.render(w, r, http.StatusOK, "search", Page{Title: title, Crumbs: []Crumb{{Label: "Поиск"}}, Wide: true, Data: d})
}

// ---------- suggestions (header dropdown) ----------

type suggestItem struct {
	Href  string `json:"href"`
	Img   string `json:"img"`
	Label string `json:"label"`
	Sub   string `json:"sub"`
}

type suggestGroup struct {
	Label string        `json:"label"`
	Items []suggestItem `json:"items"`
}

func (s *Server) suggest(v *Viewer, raw string) ([]suggestGroup, []string) {
	q := parseQuery(raw)
	key := q.Text
	if key == "" {
		for _, k := range refineKeys {
			if q.F[k.ID] != "" {
				key = q.F[k.ID]
				break
			}
		}
	}
	if len([]rune(key)) < 2 {
		return []suggestGroup{}, nil
	}
	x := s.refs(v)
	res := x.search(q, "")
	var groups []suggestGroup
	add := func(label string, items []suggestItem) {
		if len(items) > 0 {
			groups = append(groups, suggestGroup{label, items})
		}
	}
	var it []suggestItem
	for _, t := range capN(true, res.titles, 6) {
		it = append(it, suggestItem{titleURL(t), "/poster/" + t.Slug + ".svg", t.Title, fmt.Sprintf("%d · %s · %s", t.Year, kindLabel[t.Kind], t.Orig)})
	}
	add("Произведения", it)
	it = nil
	for _, p := range res.people {
		if has(p.Name, key) || has(p.Orig, key) {
			roles := make([]string, 0, len(p.Roles))
			for _, rl := range p.Roles {
				roles = append(roles, personRole[rl])
			}
			it = append(it, suggestItem{"/p/" + p.Slug, "/img/person/" + p.Slug + ".svg", p.Name, strings.Join(roles, ", ")})
		}
	}
	add("Личности", capN(true, it, 4))
	it = nil
	for _, c := range res.chars {
		if has(c.C.Name, key) {
			it = append(it, suggestItem{"/c/" + c.C.Slug, "/img/char/" + c.C.Slug + ".svg", c.C.Name, c.T.Title})
		}
	}
	add("Персонажи", capN(true, it, 3))
	it = nil
	for _, st := range res.studios {
		if has(st.Name, key) {
			it = append(it, suggestItem{"/studio/" + st.Slug, "/img/studio/" + st.Slug + ".svg", st.Name, studioKind[st.Kind]})
		}
	}
	add("Студии", capN(true, it, 3))
	var hint []string
	if q.Text != "" && len([]rune(q.Text)) >= 2 {
		for _, k := range refineKeys {
			if strings.HasPrefix(k.Key, q.Text) {
				hint = append(hint, k.Key+":")
			}
		}
	}
	if groups == nil {
		groups = []suggestGroup{}
	}
	return groups, hint
}
