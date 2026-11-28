package web

import (
	"cmp"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"sync"

	"bunshinjutsu/internal/store"
)

// People, characters and studios: pages, the credits block of a setting and
// generated portraits. Filmographies are derived from credits, characters and
// dubs; the reference set is built once per change of the base (refsCache, BACKLOG §8).

var personRole = map[string]string{
	store.RoleAuthor: "Автор произведения", store.RoleDirector: "Режиссёр", store.RoleWriter: "Сценарист",
	store.RoleComposer: "Композитор", store.RoleProducer: "Продюсер", store.RoleActor: "Актёр",
	store.RoleSeiyu: "Сэйю", store.RoleDubber: "Актёр озвучки",
}

// roleSearchKey is the search key that finds the works of a role.
var roleSearchKey = map[string]string{
	store.RoleAuthor: "автор", store.RoleDirector: "режиссёр", store.RoleWriter: "сценарист",
	store.RoleComposer: "композитор", store.RoleProducer: "продюсер", store.RoleActor: "актёр",
	store.RoleSeiyu: "сэйю", store.RoleDubber: "озвучка",
}

var studioKind = map[string]string{store.StudioAnim: "Анимационная студия", store.StudioLive: "Кино- и телестудия", store.StudioDub: "Студия озвучки"}
var dubKind = map[string]string{"dub": "дубляж", "voiceover": "закадровая"}

// animated titles have seiyu, live-action ones have actors
func animated(k store.Kind) bool { return k == store.KindAnime || k == store.KindCartoon }

func originalRole(k store.Kind) string {
	if animated(k) {
		return store.RoleSeiyu
	}
	return store.RoleActor
}

// refs is a snapshot of the reference data. It is shared between requests
// and must never be modified after refsBase returns it.
type refs struct {
	people  map[string]store.Person
	studios map[string]store.Studio
	chars   map[string]store.Character
	charsOf map[int64][]store.Character
	dubsOf  map[int64][]store.Dub
	credits map[int64]store.Credits
	titles  map[int64]*store.Title // only the titles the viewer may see
	drafts  []*store.Title         // in the cached base: drafts, kept out of titles
	list    []*store.Title         // in the cached base: titles without drafts, by ID
	folded  map[string]string      // name -> fold(name) for every name search compares

	peopleList []store.Person    // sorted by name: search walks them in the order it shows
	charList   []store.Character // by name, slug
	studioList []store.Studio    // by name
}

// refsCache keeps the reference base (BACKLOG §8). Titles or references changed:
// everything is rebuilt; only votes (ratings): the titles alone, the rest is reused.
type refsCache struct {
	mu       sync.Mutex
	gen      [2]int64 // Store.RefsGen of base
	base     *refs
	building bool
}

// refs returns the reference data as v sees it: the cached base when v sees no
// drafts (guests, almost every member), else a copy of its title map plus v's drafts.
func (s *Server) refs(v *Viewer) *refs {
	base := s.refsBase()
	var mine []*store.Title
	for _, t := range base.drafts {
		if v.Sees(t) {
			mine = append(mine, t)
		}
	}
	if len(mine) == 0 {
		return base
	}
	x := *base
	x.titles = make(map[int64]*store.Title, len(base.titles)+len(mine))
	for id, t := range base.titles {
		x.titles[id] = t
	}
	for _, t := range mine {
		x.titles[t.ID] = t
	}
	return &x
}

func (s *Server) refsBase() *refs {
	refsGen, votesGen := s.st.RefsGen() // read first: data read later can only be newer
	gen := [2]int64{refsGen, votesGen}
	s.rc.mu.Lock()
	old, oldGen := s.rc.base, s.rc.gen
	if old != nil && (oldGen == gen || s.rc.building) {
		// fresh, or another request is rebuilding: a base a moment old beats a queue
		s.rc.mu.Unlock()
		return old
	}
	s.rc.building = true
	s.rc.mu.Unlock()
	defer func() {
		s.rc.mu.Lock()
		s.rc.building = false
		s.rc.mu.Unlock()
	}()
	var x *refs
	if old != nil && oldGen[0] == refsGen {
		x = s.retitle(old)
	} else {
		x = s.buildRefs()
	}
	s.rc.mu.Lock()
	s.rc.base, s.rc.gen = x, gen
	s.rc.mu.Unlock()
	return x
}

// retitle is old with fresh titles: names did not change, ratings did.
func (s *Server) retitle(old *refs) *refs {
	x := *old
	s.fillTitles(&x)
	return &x
}

func (s *Server) fillTitles(x *refs) {
	x.titles, x.drafts, x.list = map[int64]*store.Title{}, nil, nil
	for _, t := range s.st.Titles() {
		if t.Draft {
			x.drafts = append(x.drafts, &t)
		} else {
			x.titles[t.ID] = &t
			x.list = append(x.list, &t)
		}
	}
}

func (s *Server) buildRefs() *refs {
	x := &refs{
		people: map[string]store.Person{}, studios: map[string]store.Studio{}, chars: map[string]store.Character{},
		charsOf: map[int64][]store.Character{}, dubsOf: map[int64][]store.Dub{}, credits: map[int64]store.Credits{},
		titles: map[int64]*store.Title{}, folded: map[string]string{},
	}
	add := func(names ...string) {
		for _, n := range names {
			if _, ok := x.folded[n]; !ok && n != "" {
				x.folded[n] = fold(n)
			}
		}
	}
	foldAll := func() {
		for _, t := range x.titles {
			add(t.Title, t.Orig, t.Director)
			add(t.Cast...)
			add(t.Countries...)
		}
		for _, t := range x.drafts {
			add(t.Title, t.Orig, t.Director)
			add(t.Cast...)
			add(t.Countries...)
		}
		for _, p := range x.people {
			add(p.Name, p.Orig)
		}
		for _, st := range x.studios {
			add(st.Name)
		}
		for _, c := range x.chars {
			add(c.Name)
		}
	}
	s.fillTitles(x)
	for _, p := range s.st.People() {
		x.people[p.Slug] = p
	}
	for _, st := range s.st.Studios() {
		x.studios[st.Slug] = st
	}
	for _, c := range s.st.Characters() {
		x.chars[c.Slug] = c
		x.charsOf[c.TitleID] = append(x.charsOf[c.TitleID], c)
	}
	for _, d := range s.st.Dubs(0) {
		x.dubsOf[d.TitleID] = append(x.dubsOf[d.TitleID], d)
	}
	for _, c := range s.st.AllCredits() {
		x.credits[c.TitleID] = c
	}
	foldAll()
	for _, p := range x.people {
		x.peopleList = append(x.peopleList, p)
	}
	slices.SortFunc(x.peopleList, func(a, b store.Person) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Slug, b.Slug)) })
	for _, c := range x.chars {
		x.charList = append(x.charList, c)
	}
	slices.SortFunc(x.charList, func(a, b store.Character) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Slug, b.Slug))
	})
	for _, st := range x.studios {
		x.studioList = append(x.studioList, st)
	}
	slices.SortFunc(x.studioList, func(a, b store.Studio) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Slug, b.Slug)) })
	return x
}

// work is one line of a filmography.
type work struct {
	T         store.Title
	Role      string
	Character *store.Character
	Studio    *store.Studio // dub studio for a dubber
}

// works lists everything a person did in the visible titles, newest first.
func (x *refs) works(person string) []work {
	var out []work
	for id, t := range x.titles {
		c := x.credits[id]
		for _, r := range store.MakerRoles {
			if c.ByRole(r) == person {
				out = append(out, work{T: *t, Role: r})
			}
		}
		for _, ch := range x.charsOf[id] {
			if ch.Original == person {
				out = append(out, work{T: *t, Role: originalRole(t.Kind), Character: &ch})
			}
		}
		for _, d := range x.dubsOf[id] {
			st := x.studios[d.Studio]
			for _, v := range d.Cast {
				if v.Person == person {
					ch := x.chars[v.Character]
					out = append(out, work{T: *t, Role: store.RoleDubber, Character: &ch, Studio: &st})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b work) int {
		return cmp.Or(cmp.Compare(b.T.Year, a.T.Year), cmp.Compare(a.T.ID, b.T.ID), cmp.Compare(a.Role, b.Role))
	})
	return out
}

// studioWorks: titles a studio produced or dubbed.
func (x *refs) studioWorks(slug string) []store.Title {
	var out []store.Title
	for id, t := range x.titles {
		ok := x.credits[id].Studio == slug
		for _, d := range x.dubsOf[id] {
			ok = ok || d.Studio == slug
		}
		if ok {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b store.Title) int { return cmp.Or(cmp.Compare(b.Year, a.Year), cmp.Compare(a.ID, b.ID)) })
	return out
}

// ---------- person ----------

type roleTab struct {
	ID, Label string
	N         int
	On        bool
}

type personData struct {
	Follow   followInfo
	Posts    *postsBox
	Quotes   *quotesBox
	P        store.Person
	Roles    []roleTab
	Active   string
	Rows     []work
	Works    int // distinct titles
	Others   []store.Person
	Studios  []store.Studio
	Searches []string
}

func (s *Server) personPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	p, ok := s.st.Person(r.PathValue("slug"))
	if !ok {
		s.notFound(w, r)
		return
	}
	x := s.refs(v)
	all := x.works(p.Slug)
	d := &personData{P: p}
	count := map[string]int{}
	titles := map[int64]bool{}
	dubStudios := map[string]bool{}
	for _, wk := range all {
		count[wk.Role]++
		titles[wk.T.ID] = true
		if wk.Studio != nil {
			dubStudios[wk.Studio.Slug] = true
		}
	}
	d.Works = len(titles)
	roles := slices.Clone(p.Roles)
	for _, rl := range store.PersonRoles { // a role with works but missing from the profile
		if count[rl] > 0 && !slices.Contains(roles, rl) {
			roles = append(roles, rl)
		}
	}
	d.Active = r.URL.Query().Get("role")
	if !slices.Contains(roles, d.Active) {
		d.Active = ""
		for _, rl := range roles { // first role that has works
			if count[rl] > 0 {
				d.Active = rl
				break
			}
		}
		if d.Active == "" && len(roles) > 0 {
			d.Active = roles[0]
		}
	}
	for _, rl := range roles {
		d.Roles = append(d.Roles, roleTab{rl, personRole[rl], count[rl], rl == d.Active})
		d.Searches = append(d.Searches, roleSearchKey[rl]+`:"`+p.Name+`"`)
	}
	for _, wk := range all {
		if wk.Role == d.Active {
			d.Rows = append(d.Rows, wk)
		}
	}
	// co-workers: people who share a title, most shared first
	shared := map[string]int{}
	for id := range titles {
		seen := map[string]bool{}
		c := x.credits[id]
		for _, rl := range store.MakerRoles {
			seen[c.ByRole(rl)] = true
		}
		for _, ch := range x.charsOf[id] {
			seen[ch.Original] = true
		}
		for _, dub := range x.dubsOf[id] {
			for _, vc := range dub.Cast {
				seen[vc.Person] = true
			}
		}
		for slug := range seen {
			if slug != "" && slug != p.Slug {
				shared[slug]++
			}
		}
	}
	for slug := range shared {
		if q, ok := x.people[slug]; ok {
			d.Others = append(d.Others, q)
		}
	}
	slices.SortFunc(d.Others, func(a, b store.Person) int {
		return cmp.Or(cmp.Compare(shared[b.Slug], shared[a.Slug]), cmp.Compare(a.Name, b.Name))
	})
	if len(d.Others) > 6 {
		d.Others = d.Others[:6]
	}
	for slug := range dubStudios {
		d.Studios = append(d.Studios, x.studios[slug])
	}
	slices.SortFunc(d.Studios, func(a, b store.Studio) int { return cmp.Compare(a.Name, b.Name) })
	d.Follow = s.follow(v, "p:"+p.Slug, "/p/"+p.Slug)
	d.Posts = s.postsBox(v, "p:"+p.Slug, "/p/"+p.Slug)
	d.Quotes = s.quotesBox(r, v, p.Slug, d.Posts.Titles)
	s.render(w, r, ownerStatus(r, "p:"+p.Slug, d.Posts), "person", Page{Title: p.Name, Crumbs: []Crumb{{"Личности", "/search?type=people"}, {Label: p.Name}}, Data: d})
}

// ---------- character ----------

type voice struct {
	P      store.Person
	Studio *store.Studio
	Kind   string
}

type characterData struct {
	C      store.Character
	T      store.Title
	Orig   *voice
	Voices []voice
	Others []store.Character
}

func (s *Server) characterPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	c, ok := s.st.Character(r.PathValue("slug"))
	t, okT := s.st.TitleByID(c.TitleID)
	if !ok || !okT || !v.Sees(&t) {
		s.notFound(w, r)
		return
	}
	x := s.refs(v)
	d := &characterData{C: c, T: t}
	if p, ok := x.people[c.Original]; ok {
		d.Orig = &voice{P: p, Kind: originalRole(t.Kind)}
	}
	for _, dub := range x.dubsOf[t.ID] {
		st := x.studios[dub.Studio]
		for _, vc := range dub.Cast {
			if vc.Character == c.Slug {
				d.Voices = append(d.Voices, voice{P: x.people[vc.Person], Studio: &st, Kind: dubKind[dub.Kind]})
			}
		}
	}
	for _, o := range x.charsOf[t.ID] {
		if o.Slug != c.Slug {
			d.Others = append(d.Others, o)
		}
	}
	s.render(w, r, http.StatusOK, "character", Page{Title: c.Name + " — " + t.Title, Active: string(t.Kind),
		Crumbs: append(titleCrumbs(&t), Crumb{Label: c.Name}), Data: d})
}

// ---------- studio ----------

type studioData struct {
	Follow  followInfo
	Posts   *postsBox
	Land    *landing
	S       store.Studio
	Kind    string
	Works   []store.Title
	Members []store.Person
}

func (s *Server) studioPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	st, ok := s.st.Studio(r.PathValue("slug"))
	if !ok {
		s.notFound(w, r)
		return
	}
	x := s.refs(v)
	d := &studioData{S: st, Kind: studioKind[st.Kind], Works: x.studioWorks(st.Slug)}
	members := map[string]bool{}
	for id := range x.titles {
		for _, dub := range x.dubsOf[id] {
			if dub.Studio == st.Slug {
				for _, vc := range dub.Cast {
					members[vc.Person] = true
				}
			}
		}
	}
	for slug := range members {
		d.Members = append(d.Members, x.people[slug])
	}
	slices.SortFunc(d.Members, func(a, b store.Person) int { return cmp.Compare(a.Name, b.Name) })
	d.Follow = s.follow(v, "s:"+st.Slug, "/studio/"+st.Slug)
	d.Posts = s.postsBox(v, "s:"+st.Slug, "/studio/"+st.Slug)
	d.Land = s.studioLanding(x, d.Works, st.Name, r.URL.Query().Get("v"))
	s.render(w, r, ownerStatus(r, "s:"+st.Slug, d.Posts), "studio", Page{Title: st.Name, Crumbs: []Crumb{{"Студии", "/search?type=studios"}, {Label: st.Name}}, Data: d, Wide: true})
}

// ---------- the credits block of a setting ----------

type maker struct {
	P    store.Person
	Role string
}

type charView struct {
	C      store.Character
	Orig   *voice
	Voices []voice
}

type dubLine struct {
	P store.Person
	C store.Character
}

type dubView struct {
	ID   int64
	S    store.Studio
	Kind string
	Cast []dubLine
}

type creditsView struct {
	Makers []maker
	Studio *store.Studio
	Chars  []charView
	Dubs   []dubView
}

func (cv *creditsView) Empty() bool {
	return cv == nil || (len(cv.Makers) == 0 && cv.Studio == nil && len(cv.Chars) == 0 && len(cv.Dubs) == 0)
}

func (s *Server) creditsView(v *Viewer, t *store.Title) *creditsView {
	x := s.refs(v)
	cv := &creditsView{}
	c := x.credits[t.ID]
	for _, rl := range store.MakerRoles {
		if p, ok := x.people[c.ByRole(rl)]; ok {
			cv.Makers = append(cv.Makers, maker{p, rl})
		}
	}
	if st, ok := x.studios[c.Studio]; ok {
		cv.Studio = &st
	}
	byChar := map[string]*charView{}
	for _, ch := range x.charsOf[t.ID] {
		item := charView{C: ch}
		if p, ok := x.people[ch.Original]; ok {
			item.Orig = &voice{P: p, Kind: originalRole(t.Kind)}
		}
		cv.Chars = append(cv.Chars, item)
	}
	for i := range cv.Chars {
		byChar[cv.Chars[i].C.Slug] = &cv.Chars[i]
	}
	for _, dub := range x.dubsOf[t.ID] {
		st := x.studios[dub.Studio]
		dv := dubView{ID: dub.ID, S: st, Kind: dubKind[dub.Kind]}
		for _, vc := range dub.Cast {
			p := x.people[vc.Person]
			dv.Cast = append(dv.Cast, dubLine{p, x.chars[vc.Character]})
			if item, ok := byChar[vc.Character]; ok {
				item.Voices = append(item.Voices, voice{P: p, Studio: &st})
			}
		}
		cv.Dubs = append(cv.Dubs, dv)
	}
	return cv
}

// ---------- generated portraits and logos ----------

func strHash(s string) int {
	h := uint32(7)
	for _, r := range s {
		h = h*31 + uint32(r)
	}
	return int(h & 0x7fffffff)
}

func portraitSVG(key string, hue int, label string) string {
	h := strHash(key)
	hair, face := (h%5)*8, 30+(h%3)*6
	if r := []rune(label); len(r) > 28 {
		label = string(r[:28])
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 300" width="300" height="300">
<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl(%d,60%%,62%%)"/><stop offset="1" stop-color="hsl(%d,50%%,22%%)"/></linearGradient></defs>
<rect width="300" height="300" fill="url(#g)"/>
<circle cx="%d" cy="70" r="60" fill="#fff" opacity=".12"/>
<path d="M40 300 C50 220 100 200 150 200 C200 200 250 220 260 300Z" fill="hsl(%d,25%%,%d%%)"/>
<ellipse cx="150" cy="135" rx="%d" ry="%d" fill="hsl(28,%d%%,%d%%)"/>
<path d="M%d 130 C%d 60 205 50 %d 128 C200 95 170 85 150 92 C125 85 108 100 %d 130Z" fill="hsl(%d,30%%,%d%%)"/>
<text x="150" y="288" font-family="Arial" font-size="14" fill="#fff" opacity=".75" text-anchor="middle" letter-spacing="2">%s</text>
</svg>`, hue, hue+50, 80+h%140, hue+200, 18+(h%4)*5, face+18, face+30, 35+(h%3)*8, 62+(h%4)*4,
		100-hair, 95-hair, 205+hair, 100-hair, h%40+10, 10+(h%3)*8, html.EscapeString(strings.ToUpper(label)))
}

func studioSVG(name string, hue int) string {
	r := []rune(name)
	first, short := "?", name
	if len(r) > 0 {
		first = string(r[0])
	}
	if len(r) > 12 {
		short = string(r[:12])
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200" width="200" height="200"><rect width="200" height="200" rx="24" fill="hsl(%d,55%%,40%%)"/>
<circle cx="100" cy="88" r="46" fill="none" stroke="#fff" stroke-width="10" opacity=".9"/>
<text x="100" y="104" font-family="Georgia" font-weight="700" font-size="44" fill="#fff" text-anchor="middle">%s</text>
<text x="100" y="176" font-family="Arial" font-weight="700" font-size="22" fill="#fff" text-anchor="middle">%s</text></svg>`,
		hue, html.EscapeString(first), html.EscapeString(short))
}

// image serves /img/{kind}/{slug}.svg for people, characters and studios.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	slug, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	if !ok {
		http.NotFound(w, r)
		return
	}
	kind := r.PathValue("kind")
	if _, ok := picKinds[kind]; ok && kind != store.PicTitle && s.picRedirect(w, r, kind, slug, false, 0) {
		return
	}
	var body string
	switch kind {
	case "person":
		p, ok := s.st.Person(slug)
		if !ok {
			http.NotFound(w, r)
			return
		}
		label := ""
		if len(p.Roles) > 0 {
			label = personRole[p.Roles[0]]
		}
		body = portraitSVG(slug, p.Hue, label)
	case "char":
		c, ok := s.st.Character(slug)
		if !ok {
			http.NotFound(w, r)
			return
		}
		body = portraitSVG(slug, c.Hue, c.Name)
	case "studio":
		st, ok := s.st.Studio(slug)
		if !ok {
			http.NotFound(w, r)
			return
		}
		body = studioSVG(st.Name, st.Hue)
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(body))
}

func roleText(r string) string { return personRole[r] }
