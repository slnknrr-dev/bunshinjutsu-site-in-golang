package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

var (
	Statuses = [][2]string{{"ongoing", "Выходит"}, {"finished", "Завершён"}, {"announced", "Анонс"}}
	Ages     = []string{"0+", "6+", "12+", "16+", "18+"}
	Quality  = []string{"", "HD 720", "HD 1080", "FHD", "4K"}
)

const (
	maxSeasons  = 50
	maxEpisodes = 2000
	maxSummary  = 200
)

// visible: drafts are shown only to staff and to whoever created them.
func (v *Viewer) Sees(t *store.Title) bool {
	return !t.Draft || v.Staff() || (v.User != nil && t.CreatedBy == v.User.ID)
}

// publicTitles is the catalogue without drafts.
func (s *Server) publicTitles() []store.Title {
	all := s.st.Titles()
	out := all[:0]
	for _, t := range all {
		if !t.Draft {
			out = append(out, t)
		}
	}
	return out
}

// ---------- form ----------

type editForm struct {
	T         store.Title // values shown in the form
	New       bool
	Version   int
	Summary   string
	Right     perm.EditRight
	Staff     bool
	Errors    []string
	Merged    []string // fields taken over from a concurrent edit
	Rows      []store.Season
	Kinds     [][2]string
	Statuses  [][2]string
	Ages      []string
	Quality   []string
	Presets   []perm.Preset
	Genres    []string
	Countries []string
	Sources   []string
}

func (s *Server) newEditForm(v *Viewer, t store.Title, right perm.EditRight, isNew bool) *editForm {
	f := &editForm{
		T: t, New: isNew, Version: t.Version, Right: right, Staff: v.Can(perm.EditAll),
		Statuses: Statuses, Ages: Ages, Quality: Quality, Presets: perm.Presets,
		Genres: Genres, Countries: Countries, Sources: Sources,
	}
	for _, k := range store.Kinds {
		f.Kinds = append(f.Kinds, [2]string{string(k), kindLabel[k]})
	}
	f.Rows = append(slices.Clone(t.Seasons), store.Season{}) // one empty row to add a season
	return f
}

func splitList(s string, max int) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" && !slices.Contains(out, p) {
			out = append(out, trim(p, 80))
		}
		if len(out) == max {
			break
		}
	}
	return out
}

// parseTitle applies the submitted form onto base and validates the result.
func parseTitle(r *http.Request, base store.Title, staff, isNew bool) (store.Title, []string) {
	t := base
	var errs []string
	str := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	num := func(k, label string, min, max int, opt bool) int {
		v := str(k)
		if v == "" && opt {
			return 0
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < min || n > max {
			errs = append(errs, label+": число от "+strconv.Itoa(min)+" до "+strconv.Itoa(max)+".")
		}
		return n
	}
	oneOf := func(v string, ok []string, label string) string {
		if !slices.Contains(ok, v) {
			errs = append(errs, label+": выберите значение из списка.")
		}
		return v
	}
	text := func(k, label string, min, max int) string {
		v := strings.ReplaceAll(str(k), "\r\n", "\n")
		if n := utf8.RuneCountInString(v); n < min || n > max {
			errs = append(errs, label+": от "+strconv.Itoa(min)+" до "+strconv.Itoa(max)+" символов.")
		}
		return v
	}

	if isNew {
		k := store.Kind(str("kind"))
		if !k.Valid() {
			errs = append(errs, "Тип: выберите значение из списка.")
		}
		t.Kind = k
	}
	t.Title = text("title", "Название", 1, 200)
	t.Orig = text("orig", "Оригинальное название", 0, 200)
	t.Year = num("year", "Год", 1888, 2100, false)
	t.YearEnd = num("year_end", "Год окончания", 1888, 2100, true)
	if t.YearEnd != 0 && t.YearEnd < t.Year {
		errs = append(errs, "Год окончания раньше года выхода.")
	}
	var countries []string
	for _, c := range r.PostForm["countries"] {
		countries = append(countries, oneOf(c, Countries, "Страна"))
	}
	t.Countries = keepOrder(base.Countries, countries)
	if len(t.Countries) == 0 {
		errs = append(errs, "Укажите хотя бы одну страну.")
	}
	var genres []string
	for _, g := range r.PostForm["genres"] {
		genres = append(genres, oneOf(g, Genres, "Жанр"))
	}
	t.Genres = keepOrder(base.Genres, genres)
	if len(t.Genres) == 0 {
		errs = append(errs, "Укажите хотя бы один жанр.")
	}
	t.Source = oneOf(str("source"), Sources, "Первоисточник")
	t.Status = oneOf(str("status"), []string{"ongoing", "finished", "announced"}, "Статус")
	t.Age = oneOf(str("age"), Ages, "Возраст")
	t.Quality = oneOf(str("quality"), Quality, "Качество")
	t.Duration = num("duration", "Длительность", 1, 1000, false)
	t.Director = text("director", "Режиссёр", 0, 120)
	t.Cast = splitList(r.PostFormValue("cast"), 30)
	t.Description = text("description", "Описание", 20, 5000)

	if t.Kind != store.KindMovie {
		t.Seasons = nil
		eps, aired, years := r.PostForm["s_episodes"], r.PostForm["s_aired"], r.PostForm["s_year"]
		for i := range eps {
			if strings.TrimSpace(eps[i]) == "" {
				continue // an empty row removes / does not add a season
			}
			n := len(t.Seasons) + 1
			label := strconv.Itoa(n) + " сезон"
			e, err1 := strconv.Atoi(strings.TrimSpace(eps[i]))
			a, err2 := strconv.Atoi(strings.TrimSpace(at(aired, i)))
			y, err3 := strconv.Atoi(strings.TrimSpace(at(years, i)))
			switch {
			case err1 != nil || e < 1 || e > maxEpisodes:
				errs = append(errs, label+": серий от 1 до "+strconv.Itoa(maxEpisodes)+".")
			case err2 != nil || a < 0 || a > e:
				errs = append(errs, label+": вышло — от 0 до числа серий.")
			case err3 != nil || y < 1888 || y > 2100:
				errs = append(errs, label+": укажите год.")
			}
			t.Seasons = append(t.Seasons, store.Season{N: n, Episodes: e, Aired: a, Year: y})
		}
		if len(t.Seasons) > maxSeasons {
			errs = append(errs, "Слишком много сезонов.")
		}
	} else {
		t.Seasons = nil
	}

	if staff {
		t.Access = num("access", "Уровень допуска", 0, 3, false)
		t.EditPreset = oneOf(str("edit_preset"), []string{"open", "community", "staff"}, "Пресет правки")
	}
	return t, errs
}

// keepOrder returns the chosen values keeping their previous order (the first
// country / genre is what tiles show), new ones appended: checkboxes always
// arrive in list order, which must not count as a change.
func keepOrder(prev, chosen []string) []string {
	var out []string
	for _, p := range prev {
		if slices.Contains(chosen, p) {
			out = append(out, p)
		}
	}
	for _, c := range chosen {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func at(xs []string, i int) string {
	if i < len(xs) {
		return xs[i]
	}
	return ""
}

// ---------- edit ----------

func (s *Server) editRight(w http.ResponseWriter, r *http.Request, t *store.Title) (*Viewer, perm.EditRight, bool) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.Path)
		return nil, perm.EditRight{}, false
	}
	right := perm.CanEdit(v.Role, perm.PresetByID(t.EditPreset))
	// a draft can be polished by its author until it is approved
	if t.Draft && t.CreatedBy == v.ID() && !right.OK {
		right = perm.EditRight{OK: true, Premod: true}
	}
	if !right.OK {
		s.forbidden(w, r, "Пресет «"+perm.PresetByID(t.EditPreset).Label+"» не разрешает вам править этот сеттинг.")
		return nil, right, false
	}
	return v, right, true
}

func (s *Server) renderEdit(w http.ResponseWriter, r *http.Request, code int, t *store.Title, f *editForm) {
	title := "Правка: " + t.Title
	crumbs := append(titleCrumbs(t), Crumb{Label: "Правка"})
	if f.New {
		title, crumbs = "Новый сеттинг", []Crumb{{Label: "Новый сеттинг"}}
	}
	s.render(w, r, code, "edit", Page{Title: title, Active: string(t.Kind), Crumbs: crumbs, Data: f})
}

func (s *Server) editForm(w http.ResponseWriter, r *http.Request, t *store.Title) {
	v, right, ok := s.editRight(w, r, t)
	if !ok {
		return
	}
	s.renderEdit(w, r, 200, t, s.newEditForm(v, *t, right, false))
}

// snapshotAt finds the state of a title at a given version in its history.
func (s *Server) snapshotAt(t *store.Title, version int) (store.Title, bool) {
	if t.Version == version {
		return *t, true
	}
	for _, rv := range s.st.RevisionsOf(t.ID) {
		if rv.Status != store.RevApplied {
			continue
		}
		if rv.After.Version == version {
			return rv.After, true
		}
		if rv.Before.Version == version && rv.Kind != store.RevCreate {
			return rv.Before, true
		}
	}
	return store.Title{}, false
}

func (s *Server) editSave(w http.ResponseWriter, r *http.Request, cur *store.Title) {
	v, right, ok := s.editRight(w, r, cur)
	if !ok {
		return
	}
	staff := v.Can(perm.EditAll)
	baseVersion, _ := strconv.Atoi(r.PostFormValue("version"))
	base, found := s.snapshotAt(cur, baseVersion)
	if !found {
		base = *cur
	}
	edited, errs := parseTitle(r, base, staff, false)
	summary := trim(strings.TrimSpace(r.PostFormValue("summary")), maxSummary)
	form := func(t store.Title) *editForm {
		f := s.newEditForm(v, t, right, false)
		f.Version, f.Summary, f.Errors = baseVersion, summary, errs
		return f
	}
	if len(errs) > 0 {
		s.renderEdit(w, r, http.StatusUnprocessableEntity, cur, form(edited))
		return
	}
	keys := changed(&base, &edited)
	if len(keys) == 0 {
		errs = []string{"Изменений нет."}
		s.renderEdit(w, r, http.StatusUnprocessableEntity, cur, form(edited))
		return
	}
	// someone saved in between: merge our fields onto the current state
	next := edited
	if cur.Version != baseVersion {
		var conflicts []string
		next, conflicts = merge(cur, &base, &edited, keys)
		if len(conflicts) > 0 {
			f := s.newEditForm(v, *cur, right, false)
			f.Summary = summary
			f.Errors = []string{"Пока вы редактировали, сеттинг изменили. Поля с конфликтом: " + strings.Join(conflicts, ", ") +
				". Форма обновлена до текущей версии — внесите правку ещё раз."}
			s.renderEdit(w, r, http.StatusConflict, cur, f)
			return
		}
		keys = changed(cur, &next)
		if len(keys) == 0 {
			redirect(w, r, titleURL(*cur)+"?m=saved")
			return
		}
	}

	rev := store.Revision{TitleID: cur.ID, UserID: v.ID(), Kind: store.RevEdit, Summary: summary, Fields: keys, Before: *cur, BaseVersion: cur.Version}
	if right.Premod {
		rev.Status, rev.After = store.RevPending, next
		if _, _, err := s.st.CommitEdit(nil, 0, rev, ""); err != nil {
			http.Error(w, "internal error", 500)
			return
		}
		redirect(w, r, titleURL(*cur)+"history?m=suggested")
		return
	}
	next.Version = cur.Version + 1
	rev.Status, rev.After = store.RevApplied, next
	if _, _, err := s.st.CommitEdit(&next, cur.Version, rev, ""); errors.Is(err, store.ErrStale) {
		redirect(w, r, titleURL(*cur)+"edit") // lost a race of milliseconds; reload the form
		return
	} else if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, titleURL(next)+"?m=edited")
}

// ---------- history ----------

type revView struct {
	store.Revision
	Login   string
	ModName string
	Diff    []diffRow
	CanUndo bool
}

type historyData struct {
	T     *store.Title
	Revs  []revView
	Error string
}

func (s *Server) history(w http.ResponseWriter, r *http.Request, t *store.Title, errText string) {
	v := viewerOf(r)
	d := &historyData{T: t, Error: errText}
	names := map[int64]string{}
	name := func(id int64) string {
		if id == 0 {
			return ""
		}
		if n, ok := names[id]; ok {
			return n
		}
		u, _ := s.st.UserByID(id)
		names[id] = u.Login
		return u.Login
	}
	for _, rv := range s.st.RevisionsOf(t.ID) {
		if rv.Status != store.RevApplied && !v.Staff() && rv.UserID != v.ID() {
			continue
		}
		before := rv.Before
		d.Revs = append(d.Revs, revView{
			Revision: rv, Login: name(rv.UserID), ModName: name(rv.ModBy),
			Diff:    diffRows(&before, &rv.After, rv.Fields),
			CanUndo: s.canUndo(v, t) && rv.Status == store.RevApplied && rv.Kind != store.RevCreate,
		})
	}
	code := 200
	if errText != "" {
		code = http.StatusConflict
	}
	s.render(w, r, code, "history", Page{Title: "История правок: " + t.Title, Active: string(t.Kind), Crumbs: append(titleCrumbs(t), Crumb{Label: "История правок"}), Data: d})
}

// undo reverts one applied revision: its fields go back to "before",
// unless a later edit changed them again (then it is a conflict).
func (s *Server) undo(w http.ResponseWriter, r *http.Request, cur *store.Title, revID int64) {
	v := viewerOf(r)
	if !s.canUndo(v, cur) {
		s.forbidden(w, r, "Откатывать правки могут ведущие этого сеттинга и сотрудники.")
		return
	}
	rv, ok := s.st.RevisionByID(revID)
	if !ok || rv.TitleID != cur.ID || rv.Status != store.RevApplied || rv.Kind == store.RevCreate {
		s.notFound(w, r)
		return
	}
	next, conflicts := merge(cur, &rv.After, &rv.Before, rv.Fields)
	if len(conflicts) > 0 {
		s.history(w, r, cur, "Правку #"+strconv.FormatInt(rv.ID, 10)+" нельзя откатить: поля «"+strings.Join(conflicts, "», «")+"» с тех пор меняли ещё раз. Сначала откатите более поздние правки.")
		return
	}
	keys := changed(cur, &next)
	if len(keys) == 0 {
		redirect(w, r, titleURL(*cur)+"history")
		return
	}
	next.Version = cur.Version + 1
	_, _, err := s.st.CommitEdit(&next, cur.Version, store.Revision{
		UserID: v.ID(), Kind: store.RevUndo, Status: store.RevApplied, UndoOf: rv.ID,
		Summary: "Откат правки #" + strconv.FormatInt(rv.ID, 10), Fields: keys, Before: *cur, After: next, BaseVersion: cur.Version,
	}, "")
	if err != nil {
		http.Error(w, "Не удалось откатить: попробуйте ещё раз", http.StatusConflict)
		return
	}
	redirect(w, r, titleURL(next)+"history?m=undone")
}

// ---------- create ----------

func (s *Server) newSettingForm(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back=/settings/new")
		return
	}
	if !v.Can(perm.CreateSetting) {
		s.forbidden(w, r, "Создавать сеттинги могут доверенные участники и сотрудники.")
		return
	}
	t := store.Title{Kind: store.KindDorama, Year: time.Now().Year(), Status: "ongoing", Age: "16+", Duration: 45, Source: Sources[0], EditPreset: "open", Quality: ""}
	s.renderEdit(w, r, 200, &t, s.newEditForm(v, t, perm.EditRight{OK: true, Premod: !v.Staff()}, true))
}

func (s *Server) newSetting(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil || !v.Can(perm.CreateSetting) {
		s.forbidden(w, r, "Создавать сеттинги могут доверенные участники и сотрудники.")
		return
	}
	staff := v.Can(perm.EditAll)
	base := store.Title{EditPreset: "open"}
	t, errs := parseTitle(r, base, staff, true)
	summary := trim(strings.TrimSpace(r.PostFormValue("summary")), maxSummary)
	if len(errs) > 0 {
		f := s.newEditForm(v, t, perm.EditRight{OK: true, Premod: !v.Staff()}, true)
		f.Errors, f.Summary = errs, summary
		s.renderEdit(w, r, http.StatusUnprocessableEntity, &t, f)
		return
	}
	now := s.st.Now()
	t.Added = now.Format("2006-01-02")
	t.Hue = userHue(t.Title + t.Orig)
	t.CreatedBy = v.ID()
	t.Version = 1
	t.Draft = !v.Staff()
	t.Ratings, t.Votes = store.Ratings{}, store.Votes{}
	rev := store.Revision{UserID: v.ID(), Kind: store.RevCreate, Summary: summary, Status: store.RevApplied}
	if t.Draft {
		rev.Status = store.RevPending
	}
	slugBase := slugify(t.Orig)
	if slugBase == "" {
		slugBase = slugify(translit(t.Title))
	}
	if slugBase == "" {
		slugBase = "title"
	}
	rev.Fields = changed(&store.Title{}, &t)
	created, _, err := s.st.CommitEdit(&t, 0, rev, slugBase)
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	m := "created"
	if created.Draft {
		m = "draft"
	}
	redirect(w, r, titleURL(created)+"?m="+m)
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 60 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

var ruLat = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y",
	'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
	'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func translit(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if l, ok := ruLat[r]; ok {
			b.WriteString(l)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---------- moderation of edits ----------

type modRev struct {
	revView
	Title string
	Href  string
}

func (s *Server) pendingRevs() []modRev {
	var out []modRev
	for _, rv := range s.st.PendingRevisions() {
		u, _ := s.st.UserByID(rv.UserID)
		t, _ := s.st.TitleByID(rv.TitleID)
		before := rv.Before
		out = append(out, modRev{
			revView: revView{Revision: rv, Login: u.Login, Diff: diffRows(&before, &rv.After, rv.Fields)},
			Title:   t.Title, Href: titleURL(t),
		})
	}
	return out
}

// moderateRevision approves (three-way merge onto the current state) or rejects.
func (s *Server) moderateRevision(v *Viewer, id int64, approve bool, note string) (string, error) {
	rv, ok := s.st.RevisionByID(id)
	if !ok || rv.Status != store.RevPending {
		return "", store.ErrNotFound
	}
	rv.ModBy, rv.ModAt, rv.ModNote = v.ID(), s.st.Now().UTC(), trim(note, maxSummary)
	if !approve {
		rv.Status = store.RevRejected
		_, _, err := s.st.CommitEdit(nil, 0, rv, "")
		return "", err
	}
	cur, ok := s.st.TitleByID(rv.TitleID)
	if !ok {
		return "", store.ErrNotFound
	}
	next := cur
	if rv.Kind == store.RevCreate {
		next.Draft = false
	} else {
		var conflicts []string
		next, conflicts = merge(&cur, &rv.Before, &rv.After, rv.Fields)
		if len(conflicts) > 0 {
			return "Правку #" + strconv.FormatInt(rv.ID, 10) + " нельзя принять автоматически: после неё меняли поля «" +
				strings.Join(conflicts, "», «") + "». Отклоните её или попросите автора повторить.", nil
		}
	}
	next.Version = cur.Version + 1
	rv.Status, rv.Before, rv.After = store.RevApplied, cur, next
	if rv.Kind != store.RevCreate {
		rv.Fields = changed(&cur, &next)
	}
	_, _, err := s.st.CommitEdit(&next, cur.Version, rv, "")
	return "", err
}
