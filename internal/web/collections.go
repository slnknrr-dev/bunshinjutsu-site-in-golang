// Collections pages: /collections/, /collections/new, /collections/{id}[/edit|/delete|/items]
// and the "add to a collection" box on a setting page (COMMUNITY_RND §4).
package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

type collCard struct {
	store.Collection
	Owner  string
	Shown  []store.Title // titles the viewer may see
	Stack  []store.Title // first four, for the poster stack
	Count  int
	Mine   bool
	CanAdd bool       // on a setting page: the title is not in it yet
	Follow followInfo // on its own page, public ones only
}

func (s *Server) collCard(v *Viewer, c store.Collection) collCard {
	u, _ := s.st.UserByID(c.OwnerID)
	cc := collCard{Collection: c, Owner: u.Login, Mine: v.User != nil && c.OwnerID == v.ID()}
	for _, id := range c.Items {
		if t, ok := s.st.TitleByID(id); ok && v.Sees(&t) {
			cc.Shown = append(cc.Shown, t)
		}
	}
	cc.Count = len(cc.Shown)
	cc.Stack = cc.Shown[:min(4, len(cc.Shown))]
	return cc
}

// canSeeColl: public ones for everybody, personal ones for the owner and staff.
func canSeeColl(v *Viewer, c store.Collection) bool {
	return c.Public || (v.User != nil && (c.OwnerID == v.ID() || v.Staff()))
}

type collectionsData struct {
	Mine  bool
	Items []collCard
	Perm  int
}

func (s *Server) collectionsPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	d := &collectionsData{Mine: r.URL.Query().Get("mine") == "1" && v.User != nil, Perm: v.Perm(perm.Collections)}
	owner := int64(0)
	if d.Mine {
		owner = v.ID()
	}
	for _, c := range s.st.Collections(owner) {
		d.Items = append(d.Items, s.collCard(v, c))
	}
	title := "Подборки пользователей"
	if d.Mine {
		title = "Мои подборки"
	}
	s.render(w, r, http.StatusOK, "collections", Page{Title: title, Active: "collections", Crumbs: []Crumb{{Label: "Подборки"}}, Data: d})
}

func (s *Server) collectionByPath(w http.ResponseWriter, r *http.Request) (*Viewer, store.Collection, bool) {
	v := viewerOf(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, ok := s.st.CollectionByID(id)
	if !ok || !canSeeColl(v, c) {
		s.notFound(w, r)
		return v, c, false
	}
	return v, c, true
}

func (s *Server) collectionPage(w http.ResponseWriter, r *http.Request) {
	v, c, ok := s.collectionByPath(w, r)
	if !ok {
		return
	}
	cc := s.collCard(v, c)
	if c.Public {
		cc.Follow = s.follow(v, "c:"+strconv.FormatInt(c.ID, 10), "/collections/"+strconv.FormatInt(c.ID, 10))
	}
	s.render(w, r, http.StatusOK, "collection", Page{Title: c.Title, Active: "collections",
		Crumbs: []Crumb{{"Подборки", "/collections/"}, {Label: c.Title}}, Data: &cc})
}

// ---------- form ----------

type collForm struct {
	ID       int64
	Title    string
	Desc     string
	Public   bool
	CanShare bool // collections >= 2
	Items    []store.Title
	Errors   []string
	Action   string
}

func (s *Server) requireCollector(w http.ResponseWriter, r *http.Request) *Viewer {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.Path)
		return nil
	}
	if v.Perm(perm.Collections) < 1 {
		s.forbidden(w, r, "Создавать подборки могут зарегистрированные пользователи.")
		return nil
	}
	return v
}

func (s *Server) collFormPage(w http.ResponseWriter, r *http.Request, status int, f *collForm) {
	head := "Новая подборка"
	crumbs := []Crumb{{"Подборки", "/collections/"}, {Label: "Новая"}}
	if f.ID != 0 {
		head = "Подборка: правка"
		crumbs = []Crumb{{"Подборки", "/collections/"}, {f.Title, "/collections/" + strconv.FormatInt(f.ID, 10)}, {Label: "Правка"}}
	}
	s.render(w, r, status, "collform", Page{Title: head, Active: "collections", Crumbs: crumbs, Data: f})
}

func (s *Server) collectionNewForm(w http.ResponseWriter, r *http.Request) {
	v := s.requireCollector(w, r)
	if v == nil {
		return
	}
	s.collFormPage(w, r, http.StatusOK, &collForm{CanShare: v.Perm(perm.Collections) >= 2, Action: "/collections/new"})
}

// ownColl loads a collection the viewer owns, for edit, delete and items.
func (s *Server) ownColl(w http.ResponseWriter, r *http.Request) (*Viewer, store.Collection, bool) {
	v := s.requireCollector(w, r)
	if v == nil {
		return nil, store.Collection{}, false
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, ok := s.st.CollectionByID(id)
	if !ok || !canSeeColl(v, c) {
		s.notFound(w, r)
		return nil, c, false
	}
	if c.OwnerID != v.ID() {
		s.forbidden(w, r, "Менять подборку может только её автор.")
		return nil, c, false
	}
	return v, c, true
}

func (s *Server) collectionEditForm(w http.ResponseWriter, r *http.Request) {
	v, c, ok := s.ownColl(w, r)
	if !ok {
		return
	}
	cc := s.collCard(v, c)
	s.collFormPage(w, r, http.StatusOK, &collForm{ID: c.ID, Title: c.Title, Desc: c.Desc, Public: c.Public, CanShare: v.Perm(perm.Collections) >= 2,
		Items: cc.Shown, Action: "/collections/" + strconv.FormatInt(c.ID, 10) + "/edit"})
}

// readCollForm validates title, description and visibility; a collection that
// is already public may stay so.
func readCollForm(r *http.Request, v *Viewer, f *collForm, wasPublic bool) {
	f.Title = strings.TrimSpace(r.PostFormValue("title"))
	f.Desc = strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("desc"), "\r\n", "\n"))
	f.Public = r.PostFormValue("public") == "1"
	f.CanShare = v.Perm(perm.Collections) >= 2
	if n := utf8.RuneCountInString(f.Title); n == 0 || n > 100 || !utf8.ValidString(f.Title) {
		f.Errors = append(f.Errors, "Название: от 1 до 100 знаков.")
	}
	if utf8.RuneCountInString(f.Desc) > 1000 || !utf8.ValidString(f.Desc) {
		f.Errors = append(f.Errors, "Описание: до 1000 знаков.")
	}
	if f.Public && !f.CanShare && !wasPublic {
		f.Errors = append(f.Errors, "Публичные подборки — после подтверждения почты; пока подборка может быть только личной.")
	}
}

func (s *Server) collectionCreate(w http.ResponseWriter, r *http.Request) {
	v := s.requireCollector(w, r)
	if v == nil {
		return
	}
	f := &collForm{Action: "/collections/new"}
	readCollForm(r, v, f, false)
	var items []int64
	if tid, err := strconv.ParseInt(r.PostFormValue("title_id"), 10, 64); err == nil {
		if t, ok := s.st.TitleByID(tid); ok && v.Sees(&t) {
			items = append(items, tid) // "into a new collection" from a setting page
		}
	}
	if len(f.Errors) > 0 {
		s.collFormPage(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	c, err := s.st.SaveCollection(store.Collection{OwnerID: v.ID(), Title: f.Title, Desc: f.Desc, Public: f.Public, Items: items})
	if errors.Is(err, store.ErrTooMany) {
		f.Errors = append(f.Errors, "У вас уже "+strconv.Itoa(store.MaxCollections)+" подборок — это предел.")
		s.collFormPage(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/collections/"+strconv.FormatInt(c.ID, 10)+"?m=coll-created")
}

func (s *Server) collectionSave(w http.ResponseWriter, r *http.Request) {
	v, c, ok := s.ownColl(w, r)
	if !ok {
		return
	}
	f := &collForm{ID: c.ID, Action: "/collections/" + strconv.FormatInt(c.ID, 10) + "/edit"}
	readCollForm(r, v, f, c.Public)
	if len(f.Errors) > 0 {
		f.Items = s.collCard(v, c).Shown
		s.collFormPage(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	c.Title, c.Desc, c.Public = f.Title, f.Desc, f.Public
	if _, err := s.st.SaveCollection(c); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/collections/"+strconv.FormatInt(c.ID, 10)+"?m=saved")
}

func (s *Server) collectionDelete(w http.ResponseWriter, r *http.Request) {
	_, c, ok := s.ownColl(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != "1" {
		http.Error(w, "Подтвердите удаление.", http.StatusBadRequest)
		return
	}
	if err := s.st.DeleteCollection(c.ID); err != nil {
		s.notFound(w, r)
		return
	}
	redirect(w, r, "/collections/?mine=1&m=coll-deleted")
}

// collectionItems handles POST /collections/{id}/items: op=add|remove, title=ID.
func (s *Server) collectionItems(w http.ResponseWriter, r *http.Request) {
	v, c, ok := s.ownColl(w, r)
	if !ok {
		return
	}
	tid, _ := strconv.ParseInt(r.PostFormValue("title"), 10, 64)
	t, tok := s.st.TitleByID(tid)
	if !tok || !v.Sees(&t) {
		http.Error(w, "unknown title", http.StatusBadRequest)
		return
	}
	m := "coll-added"
	switch i := slices.Index(c.Items, tid); {
	case r.PostFormValue("op") == "remove":
		if i >= 0 {
			c.Items = slices.Delete(c.Items, i, i+1)
		}
		m = "coll-removed"
	case i < 0:
		c.Items = append(c.Items, tid)
	}
	if _, err := s.st.SaveCollection(c); errors.Is(err, store.ErrTooMany) {
		http.Error(w, "В подборке уже "+strconv.Itoa(store.MaxItems)+" сеттингов — это предел.", http.StatusUnprocessableEntity)
		return
	} else if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, withMsg(safeBack(r.PostFormValue("back"), "/collections/"+strconv.FormatInt(c.ID, 10)), m))
}

// collBox is the "В подборки" box on a setting page.
type collBox struct {
	Can  bool
	In   []collCard // own collections that hold the title
	Out  []collCard // own collections it can go into
	Back string
}

func (s *Server) collBox(v *Viewer, t *store.Title) collBox {
	b := collBox{Can: v.User != nil && v.Perm(perm.Collections) >= 1, Back: titleURL(*t)}
	if !b.Can {
		return b
	}
	for _, c := range s.st.Collections(v.ID()) {
		cc := collCard{Collection: c, Mine: true}
		if slices.Contains(c.Items, t.ID) {
			b.In = append(b.In, cc)
		} else {
			b.Out = append(b.Out, cc)
		}
	}
	return b
}
