package web

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"bunshinjutsu/internal/store"
)

var Genres = []string{
	"драма", "комедия", "мелодрама", "детектив", "триллер", "фантастика", "фэнтези",
	"боевик", "приключения", "ужасы", "исторический", "криминал", "романтика", "повседневность",
	"школа", "мистика", "психологический", "спорт",
}
var Countries = []string{"Южная Корея", "Япония", "Китай", "Тайвань", "Таиланд", "США", "Великобритания", "Россия", "Франция"}
var Sources = []string{"Оригинальный сюжет", "Экранизация манги", "Экранизация манхвы", "Экранизация романа", "Экранизация веб-новеллы"}

const (
	yearMin = 1980
	yearMax = 2026
)

type scope struct {
	Kind    store.Kind
	Source  string
	Heading string
	Active  string
	Home    bool
}

// Filter is the parsed catalogue query.
type Filter struct {
	Genres, Countries, Kinds []string
	RSrc                     string
	RMin, RMax               float64
	YMin, YMax               int
	Status, Source, Q        string
	Letter                   string
	Sort                     string
}

func parseFilter(q url.Values, sc scope) Filter {
	f := Filter{
		Genres: q["genre"], Countries: q["country"], Kinds: q["kind"],
		RSrc: q.Get("rsrc"), RMin: 0, RMax: 10, YMin: yearMin, YMax: yearMax,
		Status: q.Get("status"), Source: q.Get("source"), Q: strings.TrimSpace(q.Get("q")),
		Letter: q.Get("letter"), Sort: q.Get("sort"),
	}
	if f.RSrc != "kp" && f.RSrc != "imdb" {
		f.RSrc = "site"
	}
	if v, err := strconv.ParseFloat(q.Get("rmin"), 64); err == nil {
		f.RMin = v
	}
	if v, err := strconv.ParseFloat(q.Get("rmax"), 64); err == nil {
		f.RMax = v
	}
	if v, err := strconv.Atoi(q.Get("ymin")); err == nil {
		f.YMin = v
	}
	if v, err := strconv.Atoi(q.Get("ymax")); err == nil {
		f.YMax = v
	}
	if sc.Kind != "" {
		f.Kinds = []string{string(sc.Kind)}
	}
	if sc.Source != "" {
		f.Source = sc.Source
	}
	switch f.Sort {
	case "rating", "year", "title":
	default:
		f.Sort = "added"
	}
	return f
}

func rating(t *store.Title, src string) float64 {
	switch src {
	case "kp":
		return t.Ratings.KP
	case "imdb":
		return t.Ratings.IMDB
	}
	return t.Ratings.Site
}

func firstLetter(t *store.Title) string {
	r := []rune(strings.ToUpper(t.Title))
	if len(r) == 0 {
		return "#"
	}
	c := r[0]
	if c == 'Ё' {
		c = 'Е'
	}
	if c >= 'А' && c <= 'Я' {
		return string(c)
	}
	return "#"
}

func (f Filter) Match(t *store.Title) bool {
	if len(f.Kinds) > 0 && !slices.Contains(f.Kinds, string(t.Kind)) {
		return false
	}
	for _, g := range f.Genres {
		if !slices.Contains(t.Genres, g) {
			return false
		}
	}
	if len(f.Countries) > 0 && !slices.ContainsFunc(f.Countries, func(c string) bool { return slices.Contains(t.Countries, c) }) {
		return false
	}
	r := rating(t, f.RSrc)
	// the slider's ends read "earlier" and "later": there they set no bound
	if r < f.RMin || r > f.RMax || (f.YMin > yearMin && t.Year < f.YMin) || (f.YMax < yearMax && t.Year > f.YMax) {
		return false
	}
	if f.Status != "" && t.Status != f.Status {
		return false
	}
	if f.Source != "" && t.Source != f.Source {
		return false
	}
	if f.Letter != "" && firstLetter(t) != f.Letter {
		return false
	}
	if f.Q != "" {
		q := strings.ToLower(f.Q)
		if !strings.Contains(strings.ToLower(t.Title), q) && !strings.Contains(strings.ToLower(t.Orig), q) &&
			!strings.Contains(strings.ToLower(t.Director), q) {
			return false
		}
	}
	return true
}

// ruKey orders Cyrillic titles alphabetically with Ё next to Е.
func ruKey(s string) string {
	return strings.NewReplacer("ё", "е", "Ё", "Е").Replace(strings.ToLower(s))
}

func (f Filter) Apply(all []store.Title) []store.Title {
	ps := make([]*store.Title, len(all))
	for i := range all {
		ps[i] = &all[i]
	}
	return vals(f.apply(ps))
}

// apply filters and sorts pointers: titles are large, swapping values dominated big catalogues.
func (f Filter) apply(all []*store.Title) []*store.Title {
	var out []*store.Title
	for _, t := range all {
		if f.Match(t) {
			out = append(out, t)
		}
	}
	var keys map[*store.Title]string
	if f.Sort == "title" {
		keys = ruKeys(out)
	}
	slices.SortStableFunc(out, func(a, b *store.Title) int {
		switch f.Sort {
		case "rating":
			return cmpF(rating(b, f.RSrc), rating(a, f.RSrc))
		case "year":
			return b.Year - a.Year
		case "title":
			return strings.Compare(keys[a], keys[b])
		}
		return strings.Compare(b.Added, a.Added)
	})
	return out
}

func ruKeys(ts []*store.Title) map[*store.Title]string {
	m := make(map[*store.Title]string, len(ts))
	for _, t := range ts {
		m[t] = ruKey(t.Title)
	}
	return m
}

func vals(ps []*store.Title) []store.Title {
	out := make([]store.Title, len(ps))
	for i, p := range ps {
		out[i] = *p
	}
	return out
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// activeFilters counts filters that differ from their defaults (badge on mobile).
func activeFilters(q url.Values) int {
	n := 0
	for k, vs := range q {
		switch k {
		case "view", "page", "sort", "rsrc", "q":
			continue
		}
		for _, v := range vs {
			def := map[string]string{"rmin": "0", "rmax": "10", "ymin": "1980", "ymax": "2026"}[k]
			if v != "" && v != def {
				n++
				break
			}
		}
	}
	return n
}

// ---------- view models ----------

type catalogData struct {
	Scope     scope
	F         Filter
	View      string
	Count     int
	Items     []store.Title
	Groups    []alphaGroup
	Letters   []letterLink
	Page      int
	Pages     []int
	Active    int
	Top       []store.Title
	Latest    []latestEp
	Genres    []string
	Countries []string
	Sources   []string
	KindOpts  [][2]string
}

type alphaGroup struct {
	Letter string
	Head   []store.Title
	More   []store.Title
}

type letterLink struct {
	L   string
	Has bool
}

type latestEp struct {
	T    store.Title
	S, E int
}

func (s *Server) catalogPage(w http.ResponseWriter, r *http.Request, sc scope) {
	q := r.URL.Query()
	view := q.Get("view")
	if view != "cards" && view != "compact" {
		view = "grid"
	}
	all := s.refsBase().list // shared: read only
	f := parseFilter(q, sc)
	list := f.apply(all)
	d := &catalogData{
		Scope: sc, F: f, View: view, Count: len(list), Active: activeFilters(q),
		Genres: Genres, Countries: Countries, Sources: Sources,
	}
	for _, k := range store.Kinds {
		d.KindOpts = append(d.KindOpts, [2]string{string(k), kindLabel[k]})
	}
	if view == "compact" {
		d.Groups, d.Letters = alphabet(list)
	} else {
		per := 18
		if view == "cards" {
			per = 8
		}
		pages := max(1, (len(list)+per-1)/per)
		page, _ := strconv.Atoi(q.Get("page"))
		page = min(max(page, 1), pages)
		d.Page = page
		if pages > 1 {
			for i := 1; i <= pages; i++ {
				d.Pages = append(d.Pages, i)
			}
		}
		d.Items = vals(list[min((page-1)*per, len(list)):min(page*per, len(list))])
	}
	if view != "compact" {
		top := slices.Clone(all)
		slices.SortStableFunc(top, func(a, b *store.Title) int { return cmpF(b.Ratings.Site, a.Ratings.Site) })
		d.Top = vals(top[:min(8, len(top))])
	}
	if sc.Home && len(q) == 0 {
		d.Latest = latest(all, 14)
	}
	p := Page{Title: sc.Heading, Active: sc.Active, Data: d}
	if !sc.Home {
		p.Crumbs = []Crumb{{Label: sc.Heading}}
	}
	s.render(w, r, http.StatusOK, "catalog", p)
}

func latest(all []*store.Title, n int) []latestEp {
	var out []latestEp
	sorted := slices.Clone(all)
	slices.SortStableFunc(sorted, func(a, b *store.Title) int { return strings.Compare(b.Added, a.Added) })
	for _, t := range sorted {
		if len(t.Seasons) == 0 {
			continue
		}
		last := t.Seasons[len(t.Seasons)-1]
		out = append(out, latestEp{T: *t, S: last.N, E: last.Aired})
		if len(out) == n {
			break
		}
	}
	return out
}

func alphabet(list []*store.Title) ([]alphaGroup, []letterLink) {
	sorted := slices.Clone(list)
	keys := ruKeys(sorted)
	slices.SortStableFunc(sorted, func(a, b *store.Title) int { return strings.Compare(keys[a], keys[b]) })
	idx := map[string]int{}
	var groups []alphaGroup
	for _, p := range sorted {
		t := *p
		l := firstLetter(&t)
		i, ok := idx[l]
		if !ok {
			i = len(groups)
			idx[l] = i
			groups = append(groups, alphaGroup{Letter: l})
		}
		g := &groups[i]
		if len(g.Head) < 7 {
			g.Head = append(g.Head, t)
		} else {
			g.More = append(g.More, t)
		}
	}
	var letters []letterLink
	for _, l := range strings.Split("#АБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЭЮЯ", "") {
		_, ok := idx[l]
		letters = append(letters, letterLink{l, ok})
	}
	return groups, letters
}

// ---------- handlers ----------

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.catalogPage(w, r, scope{Heading: "Новинки каталога", Active: "home", Home: true})
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request) {
	s.catalogPage(w, r, scope{Heading: "Каталог", Active: "catalog"})
}

func (s *Server) mangaCatalog(w http.ResponseWriter, r *http.Request) {
	s.catalogPage(w, r, scope{Source: "Экранизация манги", Heading: "Экранизации манги", Active: "catalog"})
}

func (s *Server) random(w http.ResponseWriter, r *http.Request) {
	all := s.refsBase().list
	if len(all) == 0 {
		redirect(w, r, "/")
		return
	}
	http.Redirect(w, r, titleURL(*all[rand.IntN(len(all))]), http.StatusFound)
}

// apiPreview feeds the hover preview (static/app.js).
func (s *Server) apiPreview(w http.ResponseWriter, r *http.Request) {
	t, ok := s.st.TitleBySlug(r.PathValue("slug"))
	if !ok || !viewerOf(r).Sees(&t) {
		http.NotFound(w, r)
		return
	}
	_, total := t.AiredEpisodes()
	desc := []rune(t.Description)
	if len(desc) > 220 {
		desc = append(desc[:220], '…')
	}
	writeJSON(w, map[string]any{
		"slug": t.Slug, "url": titleURL(t), "title": t.Title, "orig": t.Orig, "year": t.Year,
		"kind": kindLabel[t.Kind], "genres": t.Genres, "countries": t.Countries, "ratings": t.Ratings,
		"status": t.Status, "access": t.Access, "description": string(desc), "poster": "/poster/" + t.Slug + ".svg",
		"seasons": len(t.Seasons), "episodes": total, "duration": t.Duration, "age": t.Age,
	})
}

// apiSuggest powers the search dropdown (static/app.js, static/mobile.js).
func (s *Server) apiSuggest(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	groups, hint := s.suggest(viewerOf(r), q)
	writeJSON(w, map[string]any{"q": q, "groups": groups, "hint": hint})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
