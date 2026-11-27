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
	"unicode"
	"unicode/utf8"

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

func foldRune(r rune) rune {
	if r = unicode.ToLower(r); r == 'ё' {
		return 'е'
	}
	return r
}

// has reports whether fold(s) contains sub (already folded) without building fold(s):
// search calls it for every name in the base (BACKLOG §9).
func has(s, sub string) bool {
	if sub == "" {
		return false
	}
	for i := 0; i < len(s); {
		if foldPrefix(s[i:], sub) {
			return true
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		i += n
	}
	return false
}

// has is has with the names of the base folded once, when the cached base was built.
func (x *refs) has(s, sub string) bool {
	if f, ok := x.folded[s]; ok {
		return sub != "" && strings.Contains(f, sub)
	}
	return has(s, sub)
}

func foldPrefix(s, sub string) bool {
	for _, want := range sub {
		r, n := utf8.DecodeRuneInString(s)
		if n == 0 || foldRune(r) != want {
			return false
		}
		s = s[n:]
	}
	return true
}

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
	for id, v := range q.F {
		if !x.titleHas(t, id, v) {
			return false
		}
	}
	return q.Text == "" || x.has(t.Title, q.Text) || x.has(t.Orig, q.Text)
}

// titleHas checks one key:value refinement (a switch, not a map of closures: it runs for every title).
func (x *refs) titleHas(t *store.Title, id, v string) bool {
	c := x.credits[t.ID]
	anyChar := func(ok func(store.Character) bool) bool { return slices.ContainsFunc(x.charsOf[t.ID], ok) }
	switch id {
	case "author":
		return x.has(x.personName(c.Author), v)
	case "director":
		return x.has(x.personName(c.Director), v) || x.has(t.Director, v)
	case "writer":
		return x.has(x.personName(c.Writer), v)
	case "composer":
		return x.has(x.personName(c.Composer), v)
	case "producer":
		return x.has(x.personName(c.Producer), v)
	case "actor":
		return !animated(t.Kind) && (anyChar(func(ch store.Character) bool { return x.has(x.personName(ch.Original), v) }) ||
			slices.ContainsFunc(t.Cast, func(n string) bool { return x.has(n, v) }))
	case "seiyu":
		return animated(t.Kind) && anyChar(func(ch store.Character) bool { return x.has(x.personName(ch.Original), v) })
	case "dub":
		return slices.ContainsFunc(x.dubsOf[t.ID], func(d store.Dub) bool {
			return x.has(x.studioName(d.Studio), v) || slices.ContainsFunc(d.Cast, func(vc store.DubVoice) bool { return x.has(x.personName(vc.Person), v) })
		})
	case "studio":
		return x.has(x.studioName(c.Studio), v) || slices.ContainsFunc(x.dubsOf[t.ID], func(d store.Dub) bool { return x.has(x.studioName(d.Studio), v) })
	case "character":
		return anyChar(func(ch store.Character) bool { return x.has(ch.Name, v) })
	case "genre":
		return slices.ContainsFunc(t.Genres, func(g string) bool { return strings.HasPrefix(fold(g), v) })
	case "year":
		return strconv.Itoa(t.Year) == v
	case "country":
		return slices.ContainsFunc(t.Countries, func(s string) bool { return x.has(s, v) })
	case "kind":
		return x.has(kindLabel[t.Kind], v) || x.has(kindPlural[t.Kind], v)
	}
	return false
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
	T *store.Title // shared with refs: read only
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
		if x.titleMatches(t, q) {
			r.titles = append(r.titles, *t)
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
	for _, p := range x.peopleList { // sorted by name in the cached base
		if (roleF == "" || slices.Contains(p.Roles, roleF)) && (personQ == "" && !anyF || x.has(p.Name, personQ) || x.has(p.Orig, personQ)) {
			r.people = append(r.people, p)
		}
	}

	// characters: by name, or those of the matched titles when only filters are set
	for _, c := range x.charList { // sorted by name, slug
		t, visible := x.titles[c.TitleID]
		if !visible {
			continue
		}
		ok := false
		switch {
		case f["character"] != "":
			ok = x.has(c.Name, f["character"]) && matched[c.TitleID]
		case q.Text != "":
			ok = x.has(c.Name, q.Text)
		case anyF:
			ok = matched[c.TitleID]
		}
		if ok {
			r.chars = append(r.chars, charHit{c, t})
		}
	}

	// studios: by name, or the studios of the matched titles
	studioQ := cmp.Or(f["studio"], f["dub"], q.Text)
	made := map[string]bool{}
	for id := range matched {
		made[x.credits[id].Studio] = true
	}
	for _, s := range x.studioList { // sorted by name
		ok := !anyF && studioQ == ""
		if studioQ != "" {
			ok = x.has(s.Name, studioQ)
		} else if anyF {
			ok = made[s.Slug]
		}
		if ok {
			r.studios = append(r.studios, s)
		}
	}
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
		if len(it) == 4 { // the lists are sorted: the first matches are the ones shown
			break
		}
		if x.has(p.Name, key) || x.has(p.Orig, key) {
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
		if len(it) == 3 {
			break
		}
		if x.has(c.C.Name, key) {
			it = append(it, suggestItem{"/c/" + c.C.Slug, "/img/char/" + c.C.Slug + ".svg", c.C.Name, c.T.Title})
		}
	}
	add("Персонажи", capN(true, it, 3))
	it = nil
	for _, st := range res.studios {
		if len(it) == 3 {
			break
		}
		if x.has(st.Name, key) {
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
