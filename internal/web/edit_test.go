package web

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

// form builds a complete edit form for t (what the browser would submit).
func form(t store.Title) url.Values {
	f := url.Values{
		"version": {strconv.Itoa(t.Version)}, "title": {t.Title}, "orig": {t.Orig},
		"year": {strconv.Itoa(t.Year)}, "status": {t.Status}, "age": {t.Age}, "quality": {t.Quality},
		"duration": {strconv.Itoa(t.Duration)}, "director": {t.Director}, "cast": {strings.Join(t.Cast, ", ")},
		"description": {t.Description}, "source": {t.Source}, "genres": t.Genres, "countries": t.Countries,
		"access": {strconv.Itoa(t.Access)}, "edit_preset": {t.EditPreset},
	}
	if t.YearEnd != 0 {
		f.Set("year_end", strconv.Itoa(t.YearEnd))
	}
	for _, s := range t.Seasons {
		f.Add("s_episodes", strconv.Itoa(s.Episodes))
		f.Add("s_aired", strconv.Itoa(s.Aired))
		f.Add("s_year", strconv.Itoa(s.Year))
	}
	return f
}

// verified registers a user and confirms the e-mail.
func (e *env) verified(login string) *client {
	e.t.Helper()
	c, m := e.register(login, login+"-password")
	tok := tokenRe.FindStringSubmatch(m.Text)[1]
	c.post("/confirm", url.Values{"token": {tok}})
	return c
}

func (e *env) titleWith(preset string) store.Title {
	e.t.Helper()
	for _, t := range e.st.Titles() {
		if t.EditPreset == preset && t.Access == 0 && len(t.Seasons) > 0 {
			return t
		}
	}
	e.t.Fatalf("no title with preset %s", preset)
	return store.Title{}
}

func (e *env) title(id int64) store.Title {
	t, _ := e.st.TitleByID(id)
	return t
}

func TestEditPremoderationAndMerge(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	ti := e.titleWith("open") // verified users edit "open" settings through premoderation
	url0 := titleURL(ti)

	if code, body := sakura.get(url0 + "edit"); code != 200 || !strings.Contains(body, "очередь премодерации") {
		t.Fatalf("edit form: %d", code)
	}
	f := form(ti)
	f.Set("director", "Новый Режиссёр")
	f.Set("summary", "уточнила режиссёра")
	if code, body := sakura.post(url0+"edit", f); code != 200 || !strings.Contains(body, "отправлена на премодерацию") {
		t.Fatalf("suggest: %d", code)
	}
	if e.title(ti.ID).Director == "Новый Режиссёр" {
		t.Fatal("premoderated edit applied immediately")
	}
	if _, body := e.client().get(url0 + "history"); strings.Contains(body, "Новый Режиссёр") {
		t.Fatal("guest sees a pending suggestion")
	}

	// meanwhile the admin edits another field directly (no premoderation for staff)
	f = form(e.title(ti.ID))
	f.Set("description", "Новое описание сеттинга, достаточно длинное для проверки.")
	if code, body := boss.post(url0+"edit", f); code != 200 || !strings.Contains(body, "Правка сохранена") {
		t.Fatalf("direct edit: %d", code)
	}
	if v := e.title(ti.ID).Version; v != 1 {
		t.Fatalf("version = %d", v)
	}

	// approving sakura's suggestion merges it on top: both changes survive
	pend := e.st.PendingRevisions()
	if len(pend) != 1 {
		t.Fatalf("pending = %d", len(pend))
	}
	if _, body := boss.get("/admin/moderation"); !strings.Contains(body, "уточнила режиссёра") {
		t.Fatal("suggestion missing from the moderation queue")
	}
	boss.post("/admin/revisions/"+itoa(pend[0].ID), url.Values{"action": {"approve"}})
	got := e.title(ti.ID)
	if got.Director != "Новый Режиссёр" || !strings.HasPrefix(got.Description, "Новое описание") || got.Version != 2 {
		t.Fatalf("after approve: %q / %q / v%d", got.Director, got.Description, got.Version)
	}

	// a suggestion on a field that was changed since → conflict, nothing applied
	f = form(got)
	f.Set("description", "Версия сакуры: тоже длинное описание для проверки.")
	sakura.post(url0+"edit", f)
	f = form(got)
	f.Set("description", "Версия админа: тоже длинное описание для проверки.")
	boss.post(url0+"edit", f)
	pend = e.st.PendingRevisions()
	_, body := boss.post("/admin/revisions/"+itoa(pend[0].ID), url.Values{"action": {"approve"}})
	if !strings.Contains(body, "нельзя принять автоматически") || !strings.Contains(body, "Описание") {
		t.Fatal("conflict not reported")
	}
	if !strings.HasPrefix(e.title(ti.ID).Description, "Версия админа") {
		t.Fatal("conflicting suggestion overwrote the admin's edit")
	}
	boss.post("/admin/revisions/"+itoa(pend[0].ID), url.Values{"action": {"reject"}, "note": {"уже исправлено"}})
	if r, _ := e.st.RevisionByID(pend[0].ID); r.Status != store.RevRejected || r.ModNote != "уже исправлено" {
		t.Fatalf("reject: %+v", r.Status)
	}
	// the author sees the rejection in the history
	if _, body := sakura.get(url0 + "history"); !strings.Contains(body, "отклонена") {
		t.Fatal("author does not see the rejected revision")
	}
}

func TestEditPermissionsAndValidation(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	staffOnly := e.titleWith("staff")
	if code, _ := sakura.get(titleURL(staffOnly) + "edit"); code != 403 {
		t.Fatalf("verified opened a staff-only form: %d", code)
	}
	if code, _ := sakura.post(titleURL(staffOnly)+"edit", form(staffOnly)); code != 403 {
		t.Fatalf("verified saved a staff-only setting: %d", code)
	}
	if code, body := e.client().get(titleURL(staffOnly) + "edit"); code != 200 || !strings.Contains(body, "Вход") {
		t.Fatal("guest must be sent to login")
	}

	// non-staff cannot raise the access level: the field is ignored for them
	open := e.titleWith("open")
	f := form(open)
	f.Set("access", "3")
	f.Set("title", open.Title+"!")
	sakura.post(titleURL(open)+"edit", f)
	for _, r := range e.st.PendingRevisions() {
		if r.After.Access != open.Access {
			t.Fatal("a user changed the access level")
		}
	}

	bad := form(open)
	bad.Set("title", "")
	bad.Set("year", "1700")
	bad.Del("genres")
	code, body := boss.post(titleURL(open)+"edit", bad)
	if code != 422 || !strings.Contains(body, "Название") || !strings.Contains(body, "Год") || !strings.Contains(body, "жанр") {
		t.Fatalf("validation: %d", code)
	}
	if code, body := boss.post(titleURL(open)+"edit", form(open)); code != 422 || !strings.Contains(body, "Изменений нет") {
		t.Fatalf("empty edit: %d", code)
	}
	// checkboxes come back in list order: reordering alone is not a change
	reordered := form(open)
	slices.Reverse(reordered["genres"])
	slices.Reverse(reordered["countries"])
	if code, _ := boss.post(titleURL(open)+"edit", reordered); code != 422 {
		t.Fatalf("genre order counted as a change: %d", code)
	}

	// seasons: add one, then remove it by clearing the row
	f = form(e.title(open.ID))
	f.Add("s_episodes", "8")
	f.Add("s_aired", "2")
	f.Add("s_year", "2026")
	boss.post(titleURL(open)+"edit", f)
	if n := len(e.title(open.ID).Seasons); n != len(open.Seasons)+1 {
		t.Fatalf("seasons = %d", n)
	}
	f = form(e.title(open.ID))
	eps := f["s_episodes"]
	eps[len(eps)-1] = ""
	boss.post(titleURL(open)+"edit", f)
	if n := len(e.title(open.ID).Seasons); n != len(open.Seasons) {
		t.Fatalf("season not removed: %d", n)
	}
	f = form(e.title(open.ID))
	f["s_aired"][0] = "999"
	if code, _ := boss.post(titleURL(open)+"edit", f); code != 422 {
		t.Fatal("aired > episodes accepted")
	}
}

func TestConcurrentDirectEdits(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	ti := e.titleWith("staff")
	stale := form(ti) // form opened at version 0

	f := form(ti)
	f.Set("director", "Первый")
	boss.post(titleURL(ti)+"edit", f)

	stale.Set("age", "18+") // a different field: merged
	if stale.Get("age") == ti.Age {
		stale.Set("age", "6+")
	}
	if code, body := boss.post(titleURL(ti)+"edit", stale); code != 200 || !strings.Contains(body, "Правка сохранена") {
		t.Fatalf("merge of a stale form: %d", code)
	}
	got := e.title(ti.ID)
	if got.Director != "Первый" || got.Age != stale.Get("age") || got.Version != 2 {
		t.Fatalf("after merge: %q %q v%d", got.Director, got.Age, got.Version)
	}

	stale.Set("director", "Второй") // same field as the concurrent edit: conflict
	code, body := boss.post(titleURL(ti)+"edit", stale)
	if code != 409 || !strings.Contains(body, "Режиссёр") {
		t.Fatalf("conflict: %d", code)
	}
	if e.title(ti.ID).Director != "Первый" {
		t.Fatal("conflicting stale form overwrote the newer value")
	}
}

func TestUndo(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	ti := e.titleWith("staff")
	orig := ti.Director

	f := form(ti)
	f.Set("director", "А")
	boss.post(titleURL(ti)+"edit", f)
	f = form(e.title(ti.ID))
	f.Set("director", "Б")
	f.Set("age", "0+")
	boss.post(titleURL(ti)+"edit", f)
	revs := e.st.RevisionsOf(ti.ID) // newest first
	first, second := revs[1], revs[0]

	if code, _ := sakura.post(titleURL(ti)+"history/"+itoa(second.ID)+"/undo", url.Values{}); code != 403 {
		t.Fatalf("verified user undid an edit: %d", code)
	}
	// undoing the first edit conflicts: the director changed again later
	code, body := boss.post(titleURL(ti)+"history/"+itoa(first.ID)+"/undo", url.Values{})
	if code != 409 || !strings.Contains(body, "Режиссёр") {
		t.Fatalf("undo conflict: %d", code)
	}
	// undo newest, then the first one
	boss.post(titleURL(ti)+"history/"+itoa(second.ID)+"/undo", url.Values{})
	if got := e.title(ti.ID); got.Director != "А" || got.Age != ti.Age {
		t.Fatalf("after undo #2: %q %q", got.Director, got.Age)
	}
	boss.post(titleURL(ti)+"history/"+itoa(first.ID)+"/undo", url.Values{})
	if got := e.title(ti.ID); got.Director != orig {
		t.Fatalf("after undo #1: %q", got.Director)
	}
	if _, body := e.client().get(titleURL(ti) + "history"); !strings.Contains(body, "Откат правки #"+itoa(second.ID)) {
		t.Fatal("undo is not recorded in the history")
	}
}

func TestCreateDraftAndApprove(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	if code, _ := sakura.get("/settings/new"); code != 403 {
		t.Fatalf("verified user may not create settings: %d", code)
	}
	u, _ := e.st.UserByLogin("sakura")
	boss.post("/admin/users/"+itoa(u.ID), url.Values{"role": {"trusted"}})

	f := url.Values{
		"kind": {"dorama"}, "title": {"Сорок девятый день"}, "orig": {""}, "year": {"2026"}, "status": {"ongoing"},
		"age": {"16+"}, "quality": {""}, "duration": {"60"}, "source": {"Оригинальный сюжет"},
		"genres": {"драма", "мистика"}, "countries": {"Южная Корея"},
		"description": {"Сорок девять дней после ухода близкого — и одно письмо, которое меняет всё."},
		"s_episodes":  {"16"}, "s_aired": {"3"}, "s_year": {"2026"},
	}
	code, body := sakura.post("/settings/new", f)
	if code != 200 || !strings.Contains(body, "Черновик") {
		t.Fatalf("create: %d", code)
	}
	var created store.Title
	for _, x := range e.st.Titles() {
		if x.Title == "Сорок девятый день" {
			created = x
		}
	}
	if !created.Draft || created.Slug != itoa(created.ID)+"-sorok-devyatyy-den" || len(created.Seasons) != 1 {
		t.Fatalf("created: %+v", created.Slug)
	}
	guest := e.client()
	if code, _ := guest.get(titleURL(created)); code != 404 {
		t.Fatalf("guest sees a draft: %d", code)
	}
	if _, body := guest.get("/catalog/?q=Сорок"); strings.Contains(body, "Сорок девятый") {
		t.Fatal("draft listed in the catalogue")
	}
	if code, _ := sakura.get(titleURL(created)); code != 200 {
		t.Fatal("author cannot see own draft")
	}
	pend := e.st.PendingRevisions()
	if len(pend) != 1 || pend[0].Kind != store.RevCreate || pend[0].After.Slug != created.Slug {
		t.Fatalf("create revision: %+v", pend)
	}
	boss.post("/admin/revisions/"+itoa(pend[0].ID), url.Values{"action": {"approve"}})
	if code, _ := guest.get(titleURL(created)); code != 200 {
		t.Fatalf("approved setting hidden: %d", code)
	}

	// staff-created settings are public right away
	f.Set("title", "Staff Show")
	boss.post("/settings/new", f)
	for _, x := range e.st.Titles() {
		if x.Title == "Staff Show" && x.Draft {
			t.Fatal("staff setting created as draft")
		}
	}
}
