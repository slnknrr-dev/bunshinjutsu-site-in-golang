// Persona: posts on person and studio pages, quotes of people, the studio
// landing (PERSONA_RND). Posts: POST /pposts, /pposts/{id}/like, /admin/pposts/{id}.
package web

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

const (
	maxPostText = 3000
	maxQuery    = 200
)

var postKinds = []struct{ ID, Label string }{
	{"thought", "Мысль"}, {"technique", "Приём"}, {"ref", "Отсылка"}, {"query", "Поисковый запрос"}, {"text", "Текст"},
}

func postKindLabel(k string) string {
	for _, x := range postKinds {
		if x.ID == k {
			return x.Label
		}
	}
	return ""
}

// ---------- moments and frames ----------

// frameURL is the picture of a moment: the generated wide poster until real frames exist (epic VIDEO).
func frameURL(t store.Title, sec int) string {
	return "/poster/" + t.Slug + ".svg?wide=1&f=" + strconv.Itoa((sec/37)%24)
}

func clock(sec int) string {
	return strconv.Itoa(sec/60) + ":" + strconv.Itoa(sec%60/10) + strconv.Itoa(sec%10)
}

type momentView struct {
	Src, Label, Href string
}

func (s *Server) momentView(v *Viewer, m *store.Moment) *momentView {
	if m == nil {
		return nil
	}
	t, ok := s.st.TitleByID(m.TitleID)
	if !ok || !v.Sees(&t) {
		return nil
	}
	mv := &momentView{Src: frameURL(t, m.T), Label: t.Title, Href: titleURL(t)}
	if m.Frame != 0 {
		mv.Src = frameSrc(m.Frame) // a captured frame (PERSONA_RND §9)
	}
	if m.S > 0 {
		mv.Label += ", " + strconv.Itoa(m.S) + " сезон " + strconv.Itoa(m.E) + " серия"
		mv.Href += "season-" + strconv.Itoa(m.S) + "/episode-" + strconv.Itoa(m.E)
	}
	if m.T > 0 {
		mv.Label += " · " + clock(m.T)
		mv.Href += "?t=" + strconv.Itoa(m.T)
	}
	return mv
}

// readMoment parses the moment fields of a form (title, s, e, mm:ss); an empty title means no moment.
func (s *Server) readMoment(r *http.Request, v *Viewer, prefix string) (*store.Moment, string) {
	if fid, _ := strconv.ParseInt(r.PostFormValue(prefix+"frame"), 10, 64); fid != 0 {
		f, ok := s.st.FrameByID(fid)
		t, tok := s.st.TitleByID(f.TitleID)
		if !ok || f.UserID != v.ID() || !tok || !v.Sees(&t) {
			return nil, "Такого захваченного момента нет."
		}
		return &store.Moment{TitleID: f.TitleID, S: f.S, E: f.E, T: f.T, Frame: f.ID}, ""
	}
	tid, err := strconv.ParseInt(r.PostFormValue(prefix+"title"), 10, 64)
	if err != nil || tid == 0 {
		return nil, ""
	}
	t, ok := s.st.TitleByID(tid)
	if !ok || !v.Sees(&t) {
		return nil, "Такого сеттинга нет."
	}
	m := &store.Moment{TitleID: tid}
	m.S, _ = strconv.Atoi(r.PostFormValue(prefix + "s"))
	m.E, _ = strconv.Atoi(r.PostFormValue(prefix + "e"))
	if len(t.Seasons) > 0 && (m.S != 0 || m.E != 0) {
		if se := t.Season(m.S); se == nil || m.E < 1 || m.E > se.Aired {
			return nil, "Такой серии ещё нет."
		}
	} else {
		m.S, m.E = 0, 0
	}
	if x := strings.TrimSpace(r.PostFormValue(prefix + "t")); x != "" {
		mm, ss, ok := strings.Cut(x, ":")
		a, e1 := strconv.Atoi(mm)
		b, e2 := strconv.Atoi(ss)
		if !ok || e1 != nil || e2 != nil || a < 0 || b < 0 || b > 59 || a > 600 {
			return nil, "Время — в виде мм:сс, например 12:40."
		}
		m.T = a*60 + b
	}
	return m, ""
}

// ---------- references ----------

type refView struct {
	Kind, Label, Sub, Href, Img string
}

// resolveRef turns "type" + a name or slug into a stored reference.
func (s *Server) resolveRef(v *Viewer, typ, q string) (string, bool) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", false
	}
	f := fold(q)
	switch typ {
	case "title":
		for _, t := range s.st.Titles() {
			if v.Sees(&t) && (fold(t.Title) == f || t.Slug == q) {
				return "title:" + strconv.FormatInt(t.ID, 10), true
			}
		}
	case "person":
		for _, p := range s.st.People() {
			if fold(p.Name) == f || p.Slug == q {
				return "person:" + p.Slug, true
			}
		}
	case "studio":
		for _, x := range s.st.Studios() {
			if fold(x.Name) == f || x.Slug == q {
				return "studio:" + x.Slug, true
			}
		}
	case "character":
		for _, c := range s.st.Characters() {
			if t, ok := s.st.TitleByID(c.TitleID); ok && v.Sees(&t) && (fold(c.Name) == f || c.Slug == q) {
				return "character:" + c.Slug, true
			}
		}
	}
	return "", false
}

func (s *Server) refView(v *Viewer, ref string) *refView {
	typ, key, ok := strings.Cut(ref, ":")
	if !ok {
		return nil
	}
	switch typ {
	case "title":
		id, _ := strconv.ParseInt(key, 10, 64)
		if t, ok := s.st.TitleByID(id); ok && v.Sees(&t) {
			return &refView{"title", t.Title, strconv.Itoa(t.Year) + " · " + kindLabel[t.Kind], titleURL(t), "/poster/" + t.Slug + ".svg"}
		}
	case "person":
		if p, ok := s.st.Person(key); ok {
			return &refView{"person", p.Name, "личность", "/p/" + key, "/img/person/" + key + ".svg"}
		}
	case "studio":
		if x, ok := s.st.Studio(key); ok {
			return &refView{"studio", x.Name, "студия", "/studio/" + key, "/img/studio/" + key + ".svg"}
		}
	case "character":
		if c, ok := s.st.Character(key); ok {
			if t, ok := s.st.TitleByID(c.TitleID); ok && v.Sees(&t) {
				return &refView{"character", c.Name, "персонаж · " + t.Title, "/c/" + key, "/img/char/" + key + ".svg"}
			}
		}
	}
	return nil
}

// ---------- posts ----------

type pagePostView struct {
	store.PagePost
	Login     string
	KindLabel string
	Ref       *refView
	Illus     *momentView
	LikeN     int
	Liked     bool
	Own       bool
}

type postsBox struct {
	Owner  string
	Back   string
	Items  []pagePostView
	Can    bool // contribute >= 1
	Premod bool
	Staff  bool
	CSRF   string
	Signed bool
	Kinds  []struct{ ID, Label string }
	Titles []store.Title // for the illustration and the quote moment
	Frames []frameOpt    // the member's captured frames (PERSONA_RND §9)
	Error  string
	Draft  map[string]string
}

func (s *Server) pagePostView(v *Viewer, p store.PagePost) pagePostView {
	u, _ := s.st.UserByID(p.UserID)
	pv := pagePostView{PagePost: p, Login: u.Login, KindLabel: postKindLabel(p.Kind), Illus: s.momentView(v, p.Illus), LikeN: len(p.Likes), Own: v.User != nil && p.UserID == v.ID()}
	if p.Ref != "" {
		pv.Ref = s.refView(v, p.Ref)
	}
	pv.Liked = v.User != nil && slices.Contains(p.Likes, v.ID())
	return pv
}

func (s *Server) postsBox(v *Viewer, owner, back string) *postsBox {
	c := v.Perm(perm.Contribute)
	b := &postsBox{Owner: owner, Back: back, Can: v.User != nil && c >= 1, Premod: c < 2 && !v.Staff(), Staff: v.Staff(), CSRF: v.CSRF, Signed: v.User != nil, Kinds: postKinds, Draft: map[string]string{}}
	for _, p := range s.st.PagePosts(owner, v.ID(), v.Staff()) {
		b.Items = append(b.Items, s.pagePostView(v, p))
	}
	if b.Can {
		b.Frames = s.frameOpts(v)
		for _, t := range s.publicTitles() {
			if v.CanView(&t) {
				b.Titles = append(b.Titles, t)
			}
		}
	}
	return b
}

// ownerPage checks a post owner and returns its page.
func (s *Server) ownerPage(owner string) (string, bool) {
	typ, key, _ := strings.Cut(owner, ":")
	switch typ {
	case "p":
		_, ok := s.st.Person(key)
		return "/p/" + key, ok
	case "s":
		_, ok := s.st.Studio(key)
		return "/studio/" + key, ok
	}
	return "", false
}

// postPagePost handles POST /pposts: a new post on a person or studio page.
func (s *Server) postPagePost(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	c := v.Perm(perm.Contribute)
	if v.User == nil || c < 1 {
		s.forbidden(w, r, "Писать посты могут участники с подтверждённой почтой.")
		return
	}
	owner := r.PostFormValue("owner")
	page, ok := s.ownerPage(owner)
	if !ok {
		http.Error(w, "unknown page", http.StatusBadRequest)
		return
	}
	p := store.PagePost{Owner: owner, UserID: v.ID(), Kind: r.PostFormValue("kind"),
		Text: strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))}
	var errs []string
	if postKindLabel(p.Kind) == "" {
		p.Kind = "thought"
	}
	if n := utf8.RuneCountInString(p.Text); n == 0 || n > maxPostText || !utf8.ValidString(p.Text) {
		errs = append(errs, "Текст: от 1 до "+strconv.Itoa(maxPostText)+" знаков.")
	}
	switch p.Kind {
	case "ref":
		if ref, ok := s.resolveRef(v, r.PostFormValue("reftype"), r.PostFormValue("ref")); ok {
			p.Ref = ref
		} else {
			errs = append(errs, "Отсылка: не нашли такую запись — проверьте имя или название.")
		}
	case "query":
		p.Query = strings.TrimSpace(r.PostFormValue("query"))
		if n := utf8.RuneCountInString(p.Query); n == 0 || n > maxQuery {
			errs = append(errs, "Поисковый запрос: от 1 до "+strconv.Itoa(maxQuery)+" знаков.")
		}
	}
	m, merr := s.readMoment(r, v, "il_")
	if merr != "" {
		errs = append(errs, "Иллюстрация: "+merr)
	}
	p.Illus = m
	if len(errs) > 0 {
		s.renderOwnerWith(w, r, owner, http.StatusUnprocessableEntity, strings.Join(errs, " "), r.PostForm)
		return
	}
	if !s.postLimit.Allow("c" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	p.Status = store.PubPublished
	if c < 2 && !v.Staff() {
		p.Status = store.PubPending
	}
	if _, err := s.st.AddPagePost(p); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	m2 := "ppost-posted"
	if p.Status == store.PubPending {
		m2 = "ppost-pending"
	}
	redirect(w, r, withMsg(page+"#posts", m2))
}

// pageErr carries a refused post or quote form back to its page (per request).
type pageErr struct {
	owner, msg string
	status     int
	draft      map[string]string
}

type pageErrKey struct{}

// ownerStatus applies a refused form to a page's box and returns the HTTP status.
func ownerStatus(r *http.Request, owner string, b *postsBox) int {
	pe, _ := r.Context().Value(pageErrKey{}).(*pageErr)
	if pe == nil {
		return http.StatusOK
	}
	if pe.owner == owner {
		b.Error, b.Draft = pe.msg, pe.draft
	}
	if pe.owner == owner || pe.owner == "q:"+strings.TrimPrefix(owner, "p:") {
		return pe.status
	}
	return http.StatusOK
}

// renderOwnerWith shows a person or studio page again with a form error and the posted values.
func (s *Server) renderOwnerWith(w http.ResponseWriter, r *http.Request, owner string, status int, msg string, form map[string][]string) {
	typ, key, _ := strings.Cut(owner, ":")
	r.SetPathValue("slug", key)
	if typ == "q" {
		typ = "p"
	}
	draft := map[string]string{}
	for k, vs := range form {
		if len(vs) > 0 && k != "_csrf" {
			draft[k] = vs[0]
		}
	}
	r = r.WithContext(context.WithValue(r.Context(), pageErrKey{}, &pageErr{owner: owner, status: status, msg: msg, draft: draft}))
	if typ == "p" {
		s.personPage(w, r)
	} else {
		s.studioPage(w, r)
	}
}

func (s *Server) likePagePost(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	p, err := s.st.TogglePostLike(id, v.ID())
	if errors.Is(err, store.ErrConflict) {
		http.Error(w, "Свой пост отметить нельзя.", http.StatusConflict)
		return
	}
	if err != nil {
		s.notFound(w, r)
		return
	}
	page, _ := s.ownerPage(p.Owner)
	redirect(w, r, page+"#pp"+strconv.FormatInt(p.ID, 10))
}

// adminPagePost handles POST /admin/pposts/{id}: approve, reject or hide.
func (s *Server) adminPagePost(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status := map[string]string{"approve": store.PubPublished, "reject": store.PubRejected, "hide": store.PubHidden}[r.PostFormValue("action")]
	if status == "" {
		http.Error(w, "bad action", http.StatusBadRequest)
		return
	}
	p, err := s.st.SetPagePostStatus(id, status, v.ID(), strings.TrimSpace(r.PostFormValue("note")))
	if err != nil {
		s.notFound(w, r)
		return
	}
	page, _ := s.ownerPage(p.Owner)
	if status != store.PubHidden {
		s.notifyDecision(v.ID(), p.UserID, status == store.PubPublished, "Ваш пост ("+clip(p.Text, 40)+")", p.ModNote, page+"#pp"+strconv.FormatInt(p.ID, 10))
	}
	if r.PostFormValue("back") != "" {
		redirect(w, r, withMsg(page+"#posts", "saved"))
		return
	}
	redirect(w, r, "/admin/moderation?m=saved")
}

type modPagePost struct {
	View        pagePostView
	Owner, Href string
}

func (s *Server) pendingPagePosts(v *Viewer) []modPagePost {
	var out []modPagePost
	for _, p := range s.st.PendingPagePosts() {
		page, _ := s.ownerPage(p.Owner)
		out = append(out, modPagePost{s.pagePostView(v, p), s.ownerName(p.Owner), page})
	}
	return out
}

func (s *Server) ownerName(owner string) string {
	typ, key, _ := strings.Cut(owner, ":")
	if typ == "p" {
		if p, ok := s.st.Person(key); ok {
			return p.Name
		}
	} else if x, ok := s.st.Studio(key); ok {
		return x.Name
	}
	return key
}

// ---------- quotes (PERSONA_RND §4) ----------

const maxQuote = 500

type quoteView struct {
	store.Quote
	Login string
	At    *momentView
	Own   bool
}

type quotesBox struct {
	Person string
	Items  []quoteView
	Can    bool
	Premod bool
	Staff  bool
	Signed bool
	CSRF   string
	Titles []store.Title
	Frames []frameOpt
	Error  string
	Draft  map[string]string
}

func (s *Server) quoteView(v *Viewer, q store.Quote) (quoteView, bool) {
	at := s.momentView(v, &q.At)
	if at == nil {
		return quoteView{}, false // its title is not visible to the viewer
	}
	u, _ := s.st.UserByID(q.UserID)
	return quoteView{Quote: q, Login: u.Login, At: at, Own: v.User != nil && q.UserID == v.ID()}, true
}

func (s *Server) quotesBox(r *http.Request, v *Viewer, person string, titles []store.Title) *quotesBox {
	c := v.Perm(perm.Contribute)
	b := &quotesBox{Person: person, Can: v.User != nil && c >= 1, Premod: c < 2 && !v.Staff(), Staff: v.Staff(), Signed: v.User != nil, CSRF: v.CSRF, Titles: titles, Draft: map[string]string{}}
	if b.Can {
		b.Frames = s.frameOpts(v)
	}
	for _, q := range s.st.Quotes(person, v.ID(), v.Staff()) {
		if qv, ok := s.quoteView(v, q); ok {
			b.Items = append(b.Items, qv)
		}
	}
	if pe, _ := r.Context().Value(pageErrKey{}).(*pageErr); pe != nil && pe.owner == "q:"+person {
		b.Error, b.Draft = pe.msg, pe.draft
	}
	return b
}

// postQuote handles POST /quotes: person, text, q_title, q_s, q_e, q_t.
func (s *Server) postQuote(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	c := v.Perm(perm.Contribute)
	if v.User == nil || c < 1 {
		s.forbidden(w, r, "Добавлять цитаты могут участники с подтверждённой почтой.")
		return
	}
	person := r.PostFormValue("person")
	if _, ok := s.st.Person(person); !ok {
		http.Error(w, "unknown person", http.StatusBadRequest)
		return
	}
	q := store.Quote{Person: person, UserID: v.ID(), Text: strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))}
	var errs []string
	if n := utf8.RuneCountInString(q.Text); n == 0 || n > maxQuote || !utf8.ValidString(q.Text) {
		errs = append(errs, "Цитата: от 1 до "+strconv.Itoa(maxQuote)+" знаков.")
	}
	m, merr := s.readMoment(r, v, "q_")
	switch {
	case merr != "":
		errs = append(errs, "Момент: "+merr)
	case m == nil:
		errs = append(errs, "Выберите сеттинг, из которого цитата.")
	default:
		q.At = *m
	}
	if len(errs) > 0 {
		s.renderOwnerWith(w, r, "q:"+person, http.StatusUnprocessableEntity, strings.Join(errs, " "), r.PostForm)
		return
	}
	if !s.postLimit.Allow("c" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	q.Status = store.PubPublished
	if c < 2 && !v.Staff() {
		q.Status = store.PubPending
	}
	if _, err := s.st.AddQuote(q); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	msg := "quote-posted"
	if q.Status == store.PubPending {
		msg = "quote-pending"
	}
	redirect(w, r, withMsg("/p/"+person+"#quotes", msg))
}

// adminQuote handles POST /admin/quotes/{id}: approve, reject or hide.
func (s *Server) adminQuote(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status := map[string]string{"approve": store.PubPublished, "reject": store.PubRejected, "hide": store.PubHidden}[r.PostFormValue("action")]
	if status == "" {
		http.Error(w, "bad action", http.StatusBadRequest)
		return
	}
	q, err := s.st.SetQuoteStatus(id, status, v.ID(), strings.TrimSpace(r.PostFormValue("note")))
	if err != nil {
		s.notFound(w, r)
		return
	}
	if status != store.PubHidden {
		s.notifyDecision(v.ID(), q.UserID, status == store.PubPublished, "Ваша цитата («"+clip(q.Text, 40)+"»)", q.ModNote, "/p/"+q.Person+"#quotes")
	}
	if r.PostFormValue("back") != "" {
		redirect(w, r, withMsg("/p/"+q.Person+"#quotes", "saved"))
		return
	}
	redirect(w, r, "/admin/moderation?m=saved")
}

type modQuote struct {
	View         quoteView
	Person, Href string
}

func (s *Server) pendingQuotes(v *Viewer) []modQuote {
	var out []modQuote
	for _, q := range s.st.PendingQuotes() {
		if qv, ok := s.quoteView(v, q); ok {
			out = append(out, modQuote{qv, s.ownerName("p:" + q.Person), "/p/" + q.Person})
		}
	}
	return out
}

// ---------- the studio landing (PERSONA_RND §5) ----------

type ldVersion struct {
	ID, Label, Years, Icon string
	On                     bool
}

type ldScreen struct {
	ID, Kicker, Heading, Sub, Text, Frame, Href, Watch string
	Moments                                            []string
	Right                                              bool
}

type landing struct {
	Versions []ldVersion
	Active   *ldVersion
	Screens  []ldScreen
	Dots     []ldScreen // intro, screens, works: ID and Heading only
}

var eraLabels = []string{"Ранние годы", "Становление", "Зрелость"}

// studioLanding builds the versions of a studio's landing from its works: three
// eras by year and the two best-rated works; nothing is stored.
func (s *Server) studioLanding(x *refs, works []store.Title, name, pick string) *landing {
	asc := slices.Clone(works)
	slices.SortStableFunc(asc, func(a, b store.Title) int { return a.Year - b.Year })
	type version struct {
		v      ldVersion
		titles []store.Title
		work   bool
	}
	var vs []version
	if n := len(asc); n > 0 {
		part := max(1, (n+2)/3)
		for k := 0; k < 3 && k*part < n; k++ {
			w := asc[k*part : min(n, (k+1)*part)]
			years := strconv.Itoa(w[0].Year)
			if w[len(w)-1].Year != w[0].Year {
				years += "–" + strconv.Itoa(w[len(w)-1].Year)
			}
			vs = append(vs, version{ldVersion{ID: "era-" + strconv.Itoa(k+1), Label: eraLabels[k], Years: years, Icon: "⌛"}, w[:min(4, len(w))], false})
		}
		best := slices.Clone(asc)
		slices.SortStableFunc(best, func(a, b store.Title) int { return cmp.Compare(b.Ratings.Site, a.Ratings.Site) })
		for _, t := range best[:min(2, len(best))] {
			vs = append(vs, version{ldVersion{ID: "work-" + t.Slug, Label: "Эпоха «" + t.Title + "»", Years: strconv.Itoa(t.Year), Icon: "★"}, []store.Title{t}, true})
		}
	}
	l := &landing{}
	act := -1
	for i, v := range vs {
		if v.v.ID == pick {
			act = i
		}
	}
	if act < 0 && len(vs) > 0 {
		act = 0
	}
	for i := range vs {
		vs[i].v.On = i == act
		l.Versions = append(l.Versions, vs[i].v)
	}
	if act >= 0 {
		a := vs[act]
		l.Active = &l.Versions[act]
		if a.work {
			l.Screens = s.workScreens(x, a.titles[0])
		} else {
			for k, t := range a.titles {
				l.Screens = append(l.Screens, s.titleScreen(t, k))
			}
		}
	}
	l.Dots = append(l.Dots, ldScreen{ID: "scr-0", Heading: name})
	for i := range l.Screens {
		l.Screens[i].ID = "scr-" + strconv.Itoa(i+1)
		l.Screens[i].Kicker = strconv.Itoa(i+1) + " / " + strconv.Itoa(len(l.Screens)) + " · " + l.Screens[i].Kicker
		l.Screens[i].Right = i%2 == 1
		l.Dots = append(l.Dots, ldScreen{ID: l.Screens[i].ID, Heading: l.Screens[i].Heading})
	}
	l.Dots = append(l.Dots, ldScreen{ID: "works", Heading: "Работы"})
	return l
}

func titleFacts(t store.Title) []string {
	m := []string{strconv.Itoa(t.Year) + ": премьера", "★ " + strconv.FormatFloat(t.Ratings.Site, 'f', 1, 64) + " на сайте"}
	if aired, _ := t.AiredEpisodes(); len(t.Seasons) > 0 {
		m = append(m, strconv.Itoa(aired)+" "+Plural(aired, "серия", "серии", "серий"))
	} else if t.Duration > 0 {
		m = append(m, strconv.Itoa(t.Duration)+" мин")
	}
	return m
}

func (s *Server) titleScreen(t store.Title, k int) ldScreen {
	at := 300 + k*211
	return ldScreen{Kicker: strconv.Itoa(t.Year), Heading: t.Title, Sub: t.Orig, Text: clip(t.Description, 320), Moments: titleFacts(t),
		Frame: frameURL(t, at), Href: titleURL(t), Watch: "▶ Смотреть"}
}

// workScreens: the work itself, how it was made (its makers), what it left (reviews).
func (s *Server) workScreens(x *refs, t store.Title) []ldScreen {
	first := s.titleScreen(t, 0)
	cr := x.credits[t.ID]
	name := func(slug string) string {
		if p, ok := x.people[slug]; ok {
			return p.Name
		}
		return ""
	}
	var made []string
	for _, m := range []struct{ label, slug string }{{"Режиссёр", cr.Director}, {"Сценарий", cr.Writer}, {"Музыка", cr.Composer}, {"Продюсер", cr.Producer}, {"Первоисточник", cr.Author}} {
		if n := name(m.slug); n != "" {
			made = append(made, m.label+": "+n)
		}
	}
	how := ldScreen{Kicker: strconv.Itoa(t.Year), Heading: "Как это снято", Sub: t.Title, Moments: made,
		Text: "Жанры: " + strings.Join(t.Genres, ", ") + ". " + strings.Join(t.Countries, ", ") + ".", Frame: frameURL(t, 600), Href: titleURL(t) + "#credits", Watch: "Создатели →"}
	revs := s.st.Reviews(t.ID, 0, false)
	after := ldScreen{Kicker: strconv.Itoa(t.Year), Heading: "Что осталось после", Sub: t.Title, Frame: frameURL(t, 1000), Href: titleURL(t) + "#reviews", Watch: "Отзывы →",
		Moments: []string{strconv.Itoa(len(revs)) + " " + Plural(len(revs), "отзыв", "отзыва", "отзывов"), "★ " + strconv.FormatFloat(t.Ratings.Site, 'f', 1, 64) + " на сайте"}}
	if len(revs) > 0 {
		after.Text = "«" + clip(revs[0].Text, 280) + "»"
	} else {
		after.Text = "Отзывов пока нет — можно стать первым."
	}
	return []ldScreen{first, how, after}
}
