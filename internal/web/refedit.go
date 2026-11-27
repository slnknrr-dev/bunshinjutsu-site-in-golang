// Edits of reference data (people, studios, characters, dubs, credits): one
// generic engine — form, save with merge, create, history, undo, moderation —
// driven by a refKind per entity (refkinds.go). REFEDIT_RND §1–§3, BACKLOG §5.
package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// refKind describes one entity type for the engine.
type refKind[T any] struct {
	entity, noun string // store.Ref*, "личность"
	fields       fieldset[T]
	load         func(key string) (T, bool)
	keyOf        func(*T) string
	version      func(*T) int
	setVersion   func(*T, int)
	owner        func(*T) int64 // setting ID for characters, dubs, credits; nil for global entities
	page         func(*T) string
	base         func(*T) string // prefix of …/edit, …/history
	name         func(*T) string
	parse        func(r *http.Request, base T, isNew bool) (T, []string)
	form         func(e *T, f *refForm)
	assignKey    func(*T) // slug for a new entity
}

// refForm is what templates/refedit.html renders.
type refForm struct {
	Entity, Heading, Action, Back string
	New, Premod                   bool
	Version                       int
	Errors                        []string
	Summary                       string
	V                             map[string]string
	Choices                       map[string][]choice
	Roles                         []choice // person roles, Sel = checked
	Rows                          []formRow
	People                        []string // datalist
}

type choice struct {
	Value, Label string
	Sel          bool
}

// formRow is one named text input in a list (dub cast, credits).
type formRow struct{ Name, Label, Value string }

// refHandler is the non-generic face of a refKind, for moderation and history lists.
type refHandler interface {
	view(s *Server, rv store.RefRev) refRevView
	approve(s *Server, v *Viewer, rv store.RefRev) (string, error)
}

type refRevView struct {
	store.RefRev
	Login, ModName, Title, Href, UndoURL string
	Diff                                 []diffRow
	CanUndo                              bool
}

func decode[T any](raw json.RawMessage) T {
	var x T
	if len(raw) > 0 {
		json.Unmarshal(raw, &x)
	}
	return x
}

func encode(x any) json.RawMessage {
	b, _ := json.Marshal(x)
	return b
}

// ---------- rights ----------

// owner of a title-bound entity, if the viewer may see it.
func (k *refKind[T]) ownerTitle(s *Server, v *Viewer, e *T) (store.Title, bool) {
	if k.owner == nil {
		return store.Title{}, false
	}
	t, ok := s.st.TitleByID(k.owner(e))
	return t, ok && v.Sees(&t)
}

// right: global entities follow the "open" preset; the rest follow their setting (REFEDIT_RND §3).
func (k *refKind[T]) right(s *Server, v *Viewer, e *T) perm.EditRight {
	if v.User == nil {
		return perm.EditRight{}
	}
	if k.owner == nil {
		return perm.CanEdit(v.Role, perm.PresetByID("open"))
	}
	t, ok := k.ownerTitle(s, v, e)
	if !ok {
		return perm.EditRight{}
	}
	right := perm.CanEdit(v.Role, perm.PresetByID(t.EditPreset))
	if t.Draft && t.CreatedBy == v.ID() && !right.OK {
		right = perm.EditRight{OK: true, Premod: true}
	}
	return right
}

func (k *refKind[T]) canUndo(s *Server, v *Viewer, e *T) bool {
	if v.User == nil {
		return false
	}
	if k.owner == nil {
		return v.Can(perm.EditAll)
	}
	t, ok := k.ownerTitle(s, v, e)
	return ok && s.canUndo(v, &t)
}

// visible: a title-bound entity is hidden with its draft setting.
func (k *refKind[T]) visible(s *Server, v *Viewer, e *T) bool {
	if k.owner == nil {
		return true
	}
	_, ok := k.ownerTitle(s, v, e)
	return ok
}

// ---------- form ----------

func (k *refKind[T]) newForm(s *Server, e *T, right perm.EditRight, isNew bool) *refForm {
	f := &refForm{Entity: k.entity, New: isNew, Premod: right.Premod, V: map[string]string{}, Choices: map[string][]choice{}}
	if isNew {
		f.Heading = "Новая запись: " + k.noun
	} else {
		f.Heading = "Правка: " + k.name(e)
		f.Action, f.Back, f.Version = k.base(e)+"edit", k.page(e), k.version(e)
	}
	for _, p := range s.st.People() {
		f.People = append(f.People, p.Name)
	}
	k.form(e, f)
	return f
}

func (s *Server) renderRefForm(w http.ResponseWriter, r *http.Request, code int, f *refForm) {
	s.render(w, r, code, "refedit", Page{Title: f.Heading, Crumbs: []Crumb{{Label: f.Heading}}, Data: f})
}

func refEditForm[T any](s *Server, k *refKind[T], w http.ResponseWriter, r *http.Request, key string) {
	v := viewerOf(r)
	cur, ok := k.load(key)
	if !ok || !k.visible(s, v, &cur) {
		s.notFound(w, r)
		return
	}
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.Path)
		return
	}
	right := k.right(s, v, &cur)
	if !right.OK {
		s.forbidden(w, r, "У вас нет права править эту запись.")
		return
	}
	s.renderRefForm(w, r, 200, k.newForm(s, &cur, right, false))
}

// snapshotAt finds the state of an entity at a version in its history.
func refSnapshotAt[T any](s *Server, k *refKind[T], cur *T, version int) (T, bool) {
	if k.version(cur) == version {
		return *cur, true
	}
	for _, rv := range s.st.RefRevsOf(k.entity, k.keyOf(cur)) {
		if rv.Status != store.RevApplied {
			continue
		}
		if a := decode[T](rv.After); k.version(&a) == version {
			return a, true
		}
		if b := decode[T](rv.Before); rv.Kind != store.RevCreate && k.version(&b) == version {
			return b, true
		}
	}
	return *new(T), false
}

func refEditSave[T any](s *Server, k *refKind[T], w http.ResponseWriter, r *http.Request, key string) {
	v := viewerOf(r)
	cur, ok := k.load(key)
	if !ok || !k.visible(s, v, &cur) {
		s.notFound(w, r)
		return
	}
	right := k.right(s, v, &cur)
	if !right.OK {
		s.forbidden(w, r, "У вас нет права править эту запись.")
		return
	}
	if !s.st.RefExists(k.entity, key) { // credits of a setting that has none yet
		refCreateSave(s, k, w, r, cur)
		return
	}
	baseVersion, _ := strconv.Atoi(r.PostFormValue("version"))
	base, found := refSnapshotAt(s, k, &cur, baseVersion)
	if !found {
		base = cur
	}
	edited, errs := k.parse(r, base, false)
	summary := trim(strings.TrimSpace(r.PostFormValue("summary")), maxSummary)
	again := func(code int, e *T, version int, errs []string) {
		f := k.newForm(s, e, right, false)
		f.Version, f.Summary, f.Errors = version, summary, errs
		s.renderRefForm(w, r, code, f)
	}
	if len(errs) > 0 {
		again(http.StatusUnprocessableEntity, &edited, baseVersion, errs)
		return
	}
	keys := k.fields.changed(&base, &edited)
	if len(keys) == 0 {
		again(http.StatusUnprocessableEntity, &edited, baseVersion, []string{"Изменений нет."})
		return
	}
	next := edited
	if k.version(&cur) != baseVersion { // merge onto the current state, as for settings (BACKLOG §5)
		var conflicts []string
		next, conflicts = k.fields.merge(&cur, &base, &edited, keys)
		if len(conflicts) > 0 {
			again(http.StatusConflict, &cur, k.version(&cur), []string{"Пока вы редактировали, запись изменили. Поля с конфликтом: " +
				strings.Join(conflicts, ", ") + ". Форма обновлена до текущей версии — внесите правку ещё раз."})
			return
		}
		if keys = k.fields.changed(&cur, &next); len(keys) == 0 {
			redirect(w, r, withMsg(k.page(&cur), "saved"))
			return
		}
	}
	rev := store.RefRev{Entity: k.entity, Key: key, UserID: v.ID(), Kind: store.RevEdit, Summary: summary, Fields: keys,
		Before: encode(&cur), BaseVersion: k.version(&cur)}
	if k.owner != nil {
		rev.TitleID = k.owner(&cur)
	}
	if right.Premod {
		rev.Status, rev.After = store.RevPending, encode(&next)
		if _, err := s.st.CommitRef(nil, 0, rev); err != nil {
			http.Error(w, "internal error", 500)
			return
		}
		redirect(w, r, k.base(&cur)+"history?m=suggested")
		return
	}
	k.setVersion(&next, k.version(&cur)+1)
	rev.Status, rev.After = store.RevApplied, encode(&next)
	switch _, err := s.st.CommitRef(&next, k.version(&cur), rev); {
	case errors.Is(err, store.ErrStale):
		redirect(w, r, k.base(&cur)+"edit")
	case errors.Is(err, store.ErrBadRef):
		again(http.StatusUnprocessableEntity, &edited, baseVersion, []string{"Запись ссылается на то, чего нет в справочнике."})
	case err != nil:
		http.Error(w, "internal error", 500)
	default:
		redirect(w, r, withMsg(k.page(&next), "edited"))
	}
}

// ---------- create ----------

func refNewForm[T any](s *Server, k *refKind[T], w http.ResponseWriter, r *http.Request, proto T) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.RequestURI())
		return
	}
	right := k.right(s, v, &proto)
	if !right.OK {
		s.forbidden(w, r, "У вас нет права добавлять такие записи.")
		return
	}
	f := k.newForm(s, &proto, right, true)
	f.Action = r.URL.Path
	s.renderRefForm(w, r, 200, f)
}

// refCreateSave stores a new entity built on proto (owner already set).
func refCreateSave[T any](s *Server, k *refKind[T], w http.ResponseWriter, r *http.Request, proto T) {
	v := viewerOf(r)
	right := k.right(s, v, &proto)
	if !right.OK {
		s.forbidden(w, r, "У вас нет права добавлять такие записи.")
		return
	}
	e, errs := k.parse(r, proto, true)
	summary := trim(strings.TrimSpace(r.PostFormValue("summary")), maxSummary)
	if len(errs) > 0 {
		f := k.newForm(s, &e, right, true)
		f.Action, f.Summary, f.Errors = r.URL.Path, summary, errs
		s.renderRefForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	if k.assignKey != nil {
		k.assignKey(&e)
	}
	k.setVersion(&e, 1)
	var zero T
	rev := store.RefRev{Entity: k.entity, Key: k.keyOf(&e), UserID: v.ID(), Kind: store.RevCreate, Summary: summary,
		Fields: k.fields.changed(&zero, &e), After: encode(&e)}
	if k.owner != nil {
		rev.TitleID = k.owner(&e)
	}
	back := k.page(&e)
	if rev.TitleID != 0 {
		t, _ := s.st.TitleByID(rev.TitleID)
		back = titleURL(t)
	}
	if k.entity == store.RefDub {
		rev.Key = "" // the ID is assigned when the dub is stored
	}
	if right.Premod {
		rev.Status = store.RevPending
		if _, err := s.st.CommitRef(nil, 0, rev); err != nil {
			http.Error(w, "internal error", 500)
			return
		}
		redirect(w, r, withMsg(back, "suggested"))
		return
	}
	rev.Status = store.RevApplied
	if _, err := s.st.CommitRef(&e, 0, rev); err != nil {
		f := k.newForm(s, &e, right, true)
		f.Action, f.Summary, f.Errors = r.URL.Path, summary, []string{"Не удалось сохранить: запись уже есть или ссылается на то, чего нет в справочнике."}
		s.renderRefForm(w, r, http.StatusConflict, f)
		return
	}
	if k.entity == store.RefDub || k.entity == store.RefCredits {
		redirect(w, r, withMsg(back+"#credits", "created"))
		return
	}
	redirect(w, r, withMsg(k.page(&e), "created"))
}

// ---------- history and undo ----------

type refHistoryData struct {
	Heading, Back, EditURL string
	Revs                   []refRevView
	Error                  string
}

func (k *refKind[T]) revView(s *Server, v *Viewer, rv store.RefRev) refRevView {
	before, after := decode[T](rv.Before), decode[T](rv.After)
	rv2 := refRevView{RefRev: rv, Diff: k.fields.diff(&before, &after, rv.Fields)}
	if u, ok := s.st.UserByID(rv.UserID); ok {
		rv2.Login = u.Login
	}
	if u, ok := s.st.UserByID(rv.ModBy); ok && rv.ModBy != 0 {
		rv2.ModName = u.Login
	}
	cur, ok := k.load(rv.Key)
	if !ok {
		cur = after
	}
	rv2.Title, rv2.Href = k.noun+" · "+k.name(&after), k.page(&cur)
	if ok && v != nil {
		rv2.UndoURL = k.base(&cur) + "history/" + strconv.FormatInt(rv.ID, 10) + "/undo"
		rv2.CanUndo = rv.Status == store.RevApplied && rv.Kind != store.RevCreate && k.canUndo(s, v, &cur)
	}
	return rv2
}

func refHistory[T any](s *Server, k *refKind[T], w http.ResponseWriter, r *http.Request, key, errText string) {
	v := viewerOf(r)
	cur, ok := k.load(key)
	if !ok || !k.visible(s, v, &cur) {
		s.notFound(w, r)
		return
	}
	d := &refHistoryData{Heading: "История: " + k.name(&cur), Back: k.page(&cur), EditURL: k.base(&cur) + "edit", Error: errText}
	for _, rv := range s.st.RefRevsOf(k.entity, key) {
		if rv.Status != store.RevApplied && !v.Staff() && rv.UserID != v.ID() {
			continue
		}
		d.Revs = append(d.Revs, k.revView(s, v, rv))
	}
	code := 200
	if errText != "" {
		code = http.StatusConflict
	}
	s.render(w, r, code, "refhistory", Page{Title: d.Heading, Crumbs: []Crumb{{k.name(&cur), d.Back}, {Label: "История"}}, Data: d})
}

func refUndo[T any](s *Server, k *refKind[T], w http.ResponseWriter, r *http.Request, key string, revID int64) {
	v := viewerOf(r)
	cur, ok := k.load(key)
	if !ok || !k.visible(s, v, &cur) {
		s.notFound(w, r)
		return
	}
	if !k.canUndo(s, v, &cur) {
		s.forbidden(w, r, "Откатывать правки могут сотрудники и ведущие сеттинга.")
		return
	}
	rv, ok := s.st.RefRevByID(revID)
	if !ok || rv.Entity != k.entity || rv.Key != key || rv.Status != store.RevApplied || rv.Kind == store.RevCreate {
		s.notFound(w, r)
		return
	}
	before, after := decode[T](rv.Before), decode[T](rv.After)
	next, conflicts := k.fields.merge(&cur, &after, &before, rv.Fields)
	if len(conflicts) > 0 {
		refHistory(s, k, w, r, key, "Правку #"+strconv.FormatInt(rv.ID, 10)+" нельзя откатить: поля «"+strings.Join(conflicts, "», «")+
			"» с тех пор меняли ещё раз. Сначала откатите более поздние правки.")
		return
	}
	keys := k.fields.changed(&cur, &next)
	if len(keys) == 0 {
		redirect(w, r, k.base(&cur)+"history")
		return
	}
	k.setVersion(&next, k.version(&cur)+1)
	nr := store.RefRev{Entity: k.entity, Key: key, TitleID: rv.TitleID, UserID: v.ID(), Kind: store.RevUndo, Status: store.RevApplied,
		UndoOf: rv.ID, Summary: "Откат правки #" + strconv.FormatInt(rv.ID, 10), Fields: keys,
		Before: encode(&cur), After: encode(&next), BaseVersion: k.version(&cur)}
	if _, err := s.st.CommitRef(&next, k.version(&cur), nr); err != nil {
		http.Error(w, "Не удалось откатить: попробуйте ещё раз", http.StatusConflict)
		return
	}
	redirect(w, r, k.base(&next)+"history?m=undone")
}

// ---------- moderation (refHandler) ----------

func (k *refKind[T]) view(s *Server, rv store.RefRev) refRevView { return k.revView(s, nil, rv) }

// approve merges a pending revision onto the current state (or creates the entity).
func (k *refKind[T]) approve(s *Server, v *Viewer, rv store.RefRev) (string, error) {
	after := decode[T](rv.After)
	rv.ModBy, rv.ModAt, rv.Status = v.ID(), s.st.Now().UTC(), store.RevApplied
	num := "#" + strconv.FormatInt(rv.ID, 10)
	if rv.Kind == store.RevCreate {
		_, err := s.st.CommitRef(&after, 0, rv)
		switch {
		case errors.Is(err, store.ErrConflict):
			return "Запись " + num + " нельзя создать: такая уже есть. Отклоните её.", nil
		case errors.Is(err, store.ErrBadRef):
			return "Запись " + num + " ссылается на то, чего уже нет в справочнике. Отклоните её.", nil
		}
		return "", err
	}
	cur, ok := k.load(rv.Key)
	if !ok {
		return "", store.ErrNotFound
	}
	before := decode[T](rv.Before)
	next, conflicts := k.fields.merge(&cur, &before, &after, rv.Fields)
	if len(conflicts) > 0 {
		return "Правку " + num + " нельзя принять автоматически: после неё меняли поля «" + strings.Join(conflicts, "», «") +
			"». Отклоните её или попросите автора повторить.", nil
	}
	k.setVersion(&next, k.version(&cur)+1)
	rv.Before, rv.After, rv.Fields, rv.BaseVersion = encode(&cur), encode(&next), k.fields.changed(&cur, &next), k.version(&cur)
	_, err := s.st.CommitRef(&next, k.version(&cur), rv)
	if errors.Is(err, store.ErrBadRef) {
		return "Правка " + num + " ссылается на то, чего уже нет в справочнике. Отклоните её.", nil
	}
	return "", err
}

// moderateRef approves or rejects a pending reference revision.
func (s *Server) moderateRef(v *Viewer, id int64, approve bool, note string) (string, error) {
	rv, ok := s.st.RefRevByID(id)
	if !ok || rv.Status != store.RevPending {
		return "", store.ErrNotFound
	}
	h, ok := s.refKinds[rv.Entity]
	if !ok {
		return "", store.ErrNotFound
	}
	rv.ModNote = trim(note, maxSummary)
	if !approve {
		rv.ModBy, rv.ModAt, rv.Status = v.ID(), s.st.Now().UTC(), store.RevRejected
		_, err := s.st.CommitRef(nil, 0, rv)
		return "", err
	}
	return h.approve(s, v, rv)
}

func (s *Server) pendingRefRevs() []refRevView {
	var out []refRevView
	for _, rv := range s.st.PendingRefRevs() {
		if h, ok := s.refKinds[rv.Entity]; ok {
			out = append(out, h.view(s, rv))
		}
	}
	return out
}

// withMsg adds the flash code before the fragment: /x/?m=edited#credits.
func withMsg(u, m string) string {
	base, frag, _ := strings.Cut(u, "#")
	if frag != "" {
		frag = "#" + frag
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "m=" + m + frag
}
