// achievements.go: the mockup's achievements, their rules and checks, name icons, the
// /achievements page, watching progress and timed moments (ACHIEVEMENTS_RND).
package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/store"
)

type achDef struct {
	ID, Icon, Title, Desc, Rarity string
	Glyph, GlyphTitle             string // name icon (ICONS of the mockup), "" = none
	Manual                        bool   // granted by staff
}

// achievements is the mockup's list (data.ts ACHIEVEMENTS, data2.ts ICONS).
var achievements = []achDef{
	{ID: "mail", Icon: "✉", Title: "Почта подтверждена", Desc: "Подтвердить адрес электронной почты", Rarity: "common", Glyph: "❄", GlyphTitle: "Первый мороз"},
	{ID: "first-review", Icon: "✎", Title: "Первое слово", Desc: "Оставить первый отзыв", Rarity: "common"},
	{ID: "critic", Icon: "❦", Title: "Критик", Desc: "Написать 5 рецензий, одобренных модерацией", Rarity: "rare", Glyph: "✒", GlyphTitle: "Перо критика"},
	{ID: "marathon", Icon: "⏱", Title: "Марафонец", Desc: "Посмотреть 100 серий за месяц", Rarity: "rare", Glyph: "🎞", GlyphTitle: "Плёнка"},
	{ID: "curator", Icon: "☰", Title: "Куратор", Desc: "Собрать подборку с 50+ подписчиками", Rarity: "epic", Glyph: "🕊", GlyphTitle: "Журавлик"},
	{ID: "keeper", Icon: "⚑", Title: "Хранитель сеттинга", Desc: "Вести сеттинг больше полугода", Rarity: "epic", Glyph: "🏮", GlyphTitle: "Фонарь"},
	{ID: "editor", Icon: "✓", Title: "Летописец", Desc: "25 принятых правок", Rarity: "rare"},
	{ID: "forum", Icon: "☏", Title: "Голос форума", Desc: "100 сообщений на форуме", Rarity: "common"},
	{ID: "uploader", Icon: "▲", Title: "Киномеханик", Desc: "Выложить 10 видео", Rarity: "rare", Glyph: "🎙", GlyphTitle: "Голос"},
	{ID: "veteran", Icon: "★", Title: "Ветеран", Desc: "3 года на сайте", Rarity: "epic", Glyph: "✦", GlyphTitle: "Ветеран"},
	{ID: "connoisseur", Icon: "❖", Title: "Я — ценитель", Desc: "Знак отличия от сотрудников сайта", Rarity: "epic", Glyph: "❖", GlyphTitle: "Ценитель", Manual: true},
}

func achByID(id string) (achDef, bool) {
	for _, a := range achievements {
		if a.ID == id {
			return a, true
		}
	}
	return achDef{}, false
}

// earned applies the rules of ACHIEVEMENTS_RND §2 to a member.
func earned(u store.User, st store.UserStats, now time.Time) map[string]bool {
	return map[string]bool{
		"mail":         u.Verified,
		"first-review": st.Reviews >= 1,
		"critic":       st.Critiques >= 5,
		"marathon":     st.WatchedMonth >= 100,
		"curator":      st.BestCollectionFollowers >= 50,
		"keeper":       !st.LeadSince.IsZero() && now.Sub(st.LeadSince) >= 182*24*time.Hour,
		"editor":       st.Edits >= 25,
		"forum":        st.ForumPosts >= 100,
		"uploader":     st.Uploads >= 10,
		"veteran":      now.Sub(u.Created) >= 3*365*24*time.Hour,
	}
}

// checkAwards grants what a member has earned and does not hold yet; awards are never taken back.
func (s *Server) checkAwards(uid int64) {
	u, ok := s.st.UserByID(uid)
	if !ok || u.Banned {
		return
	}
	have := map[string]bool{}
	for _, id := range s.st.AwardIDs(uid) {
		have[id] = true
	}
	var rules map[string]bool
	for _, a := range achievements {
		if a.Manual || have[a.ID] {
			continue
		}
		if rules == nil {
			rules = earned(u, s.st.Stats(uid), time.Now())
		}
		if rules[a.ID] {
			s.award(uid, a.ID, a.Icon+" "+a.Title, 0)
		}
	}
}

// award grants and tells the member.
func (s *Server) award(uid int64, id, label string, by int64) bool {
	isNew, err := s.st.Grant(uid, id, by)
	if err != nil || !isNew {
		return false
	}
	u, _ := s.st.UserByID(uid)
	s.notify(0, uid, store.NotifAward, "Получена ачивка «"+label+"»", "/u/"+u.Login+"#achs")
	return true
}

// awardsAfter checks the acting member after every successful form they send.
func (s *Server) awardsAfter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if v := viewerOf(r); r.Method == http.MethodPost && v.User != nil {
			s.checkAwards(v.ID())
		}
	})
}

// ---------- name icons ----------

type uicon struct{ Glyph, Title string }

// icons are the glyphs of a member's newest awards, up to three, for ulink.
func (s *Server) icons(login string) []uicon {
	u, ok := s.st.UserByLogin(login)
	if !ok {
		return nil
	}
	var out []uicon
	for _, id := range s.st.AwardIDs(u.ID) {
		if a, ok := achByID(id); ok && a.Glyph != "" {
			out = append(out, uicon{a.Glyph, a.GlyphTitle})
			if len(out) == 3 {
				break
			}
		}
	}
	return out
}

// ---------- pages ----------

type achCard struct {
	achDef
	Got     bool
	At      time.Time
	Holders int
}

type timedCard struct {
	store.TimedAch
	Href, Frame, Moment string
	Got                 bool
}

type achData struct {
	Level    int
	Cards    []achCard
	Timed    []timedCard
	Got      int
	Owner    string // profile: whose awards; "" on /achievements
	CanCrown bool
	Crowned  bool
}

func (s *Server) achCards(uid int64, holders bool) ([]achCard, int) {
	at := map[string]time.Time{}
	if uid != 0 {
		for _, a := range s.st.Awards(uid) {
			at[a.ID] = a.At
		}
	}
	got := 0
	out := make([]achCard, len(achievements))
	for i, a := range achievements {
		t, ok := at[a.ID]
		out[i] = achCard{achDef: a, Got: ok, At: t}
		if holders {
			out[i].Holders = s.st.Holders(a.ID)
		}
		if ok {
			got++
		}
	}
	return out, got
}

// timedCards lists the timed moments a viewer may see; only the held ones when onlyGot.
func (s *Server) timedCards(v *Viewer, uid int64, onlyGot bool) []timedCard {
	have := map[string]bool{}
	if uid != 0 {
		for _, id := range s.st.AwardIDs(uid) {
			have[id] = true
		}
	}
	var out []timedCard
	for _, x := range s.st.TimedOf(0, 0, 0) {
		t, ok := s.st.TitleByID(x.TitleID)
		if !ok || !v.Sees(&t) {
			continue
		}
		got := have["t:"+strconv.FormatInt(x.ID, 10)]
		if onlyGot && !got {
			continue
		}
		m := store.Moment{TitleID: t.ID, S: x.S, E: x.E, T: x.T}
		mv := s.momentView(v, &m)
		c := timedCard{TimedAch: x, Href: partURL(t, x.S, x.E) + "?t=" + strconv.Itoa(max(0, x.T-60)), Frame: frameURL(t, x.T), Got: got}
		if mv != nil {
			c.Moment = mv.Label
		}
		out = append(out, c)
	}
	return out
}

func (s *Server) achievementsPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User != nil {
		s.checkAwards(v.ID())
	}
	d := &achData{Level: v.Level()}
	d.Cards, d.Got = s.achCards(v.ID(), true)
	d.Timed = s.timedCards(v, v.ID(), false)
	s.render(w, r, http.StatusOK, "achievements", Page{Title: "Ачивки и уровни", Active: "achievements", Crumbs: []Crumb{{Label: "Ачивки"}}, Data: d})
}

// profileAchievements is the profile's part; the owner's time-based rules are checked on view.
func (s *Server) profileAchievements(v *Viewer, u store.User) *achData {
	s.checkAwards(u.ID)
	d := &achData{Owner: u.Login, CanCrown: v.Staff() && v.ID() != u.ID}
	d.Cards, d.Got = s.achCards(u.ID, false)
	d.Timed = s.timedCards(v, u.ID, true)
	for _, id := range s.st.AwardIDs(u.ID) {
		d.Crowned = d.Crowned || id == "connoisseur"
	}
	return d
}

// crown: staff grant or revoke "connoisseur" (POST /u/{login}/award).
func (s *Server) crown(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	u, ok := s.st.UserByLogin(r.PathValue("login"))
	if !ok || u.ID == v.ID() {
		s.notFound(w, r)
		return
	}
	a, _ := achByID("connoisseur")
	if r.PostFormValue("action") == "revoke" {
		s.st.Revoke(u.ID, a.ID)
	} else {
		s.award(u.ID, a.ID, a.Icon+" "+a.Title, v.ID())
	}
	redirect(w, r, "/u/"+u.Login+"#achs")
}

// ---------- watching and timed moments ----------

// partOf reads title, s, e of a form and checks the viewer may watch that part.
func (s *Server) partOf(r *http.Request, v *Viewer) (store.Title, int, int, bool) {
	tid, _ := strconv.ParseInt(r.PostFormValue("title"), 10, 64)
	sn, _ := strconv.Atoi(r.PostFormValue("s"))
	en, _ := strconv.Atoi(r.PostFormValue("e"))
	t, ok := s.st.TitleByID(tid)
	if !ok || !v.Sees(&t) || !v.CanView(&t) {
		return t, 0, 0, false
	}
	if len(t.Seasons) == 0 {
		sn, en = 0, 0
	} else if se := t.Season(sn); se == nil || en < 1 || en > se.Episodes {
		return t, 0, 0, false
	}
	return t, sn, en, true
}

// watch: POST /watch {title, s, e, pos, dur} from the player; 204 when nothing is written.
func (s *Server) watch(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	t, sn, en, ok := s.partOf(r, v)
	pos, e1 := strconv.ParseFloat(r.PostFormValue("pos"), 64)
	dur, e2 := strconv.ParseFloat(r.PostFormValue("dur"), 64)
	if !ok || e1 != nil || e2 != nil || pos < 0 || dur <= 0 || dur > 24*3600 || pos > dur+1 {
		http.Error(w, "bad part or position", http.StatusBadRequest)
		return
	}
	saved, err := s.st.SaveWatch(store.Watch{UserID: v.ID(), TitleID: t.ID, S: sn, E: en, Pos: pos, Dur: dur})
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	if !saved {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// claimTimed: POST /achievements/timed/{id} when the player saw the moment without seeking.
func (s *Server) claimTimed(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		http.Error(w, "sign in", http.StatusUnauthorized)
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	x, ok := s.st.TimedByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	t, ok := s.st.TitleByID(x.TitleID)
	if !ok || !v.Sees(&t) || !v.CanView(&t) {
		http.NotFound(w, r)
		return
	}
	if _, has := s.findVideo(t.Slug, x.S, x.E); !has {
		http.Error(w, "no video", http.StatusConflict)
		return
	}
	isNew := s.award(v.ID(), "t:"+strconv.FormatInt(x.ID, 10), x.Icon+" "+x.Title, 0)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"new": isNew})
}

// timedFor is the player's list of a part's moments with what the viewer holds.
func (s *Server) timedFor(v *Viewer, t *store.Title, sn, en int) []map[string]any {
	have := map[string]bool{}
	if v.User != nil {
		for _, id := range s.st.AwardIDs(v.ID()) {
			have[id] = true
		}
	}
	var out []map[string]any
	for _, x := range s.st.TimedOf(t.ID, sn, en) {
		out = append(out, map[string]any{"id": x.ID, "t": x.T, "icon": x.Icon, "title": x.Title, "desc": x.Desc, "got": have["t:"+strconv.FormatInt(x.ID, 10)]})
	}
	return out
}

// ---------- admin: timed moments ----------

type timedAdmin struct {
	List   []timedCard
	Titles []store.Title
}

func (s *Server) adminTimed(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	s.adminTimedPage(w, r, v, "", http.StatusOK)
}

func (s *Server) adminTimedPage(w http.ResponseWriter, r *http.Request, v *Viewer, errText string, status int) {
	d := &adminData{Error: errText, Status: status, Timed: &timedAdmin{List: s.timedCards(v, 0, false), Titles: s.st.Titles()}}
	s.adminPage(w, r, v, "timed", "Ачивки по таймингу", d)
}

// adminTimedSave: POST /admin/timed creates a moment; POST /admin/timed/{id} with action=delete removes one.
func (s *Server) adminTimedSave(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	if id := r.PathValue("id"); id != "" {
		n, _ := strconv.ParseInt(id, 10, 64)
		if err := s.st.DeleteTimed(n); errors.Is(err, store.ErrNotFound) {
			s.notFound(w, r)
			return
		}
		redirect(w, r, withMsg("/admin/timed", "saved"))
		return
	}
	t, sn, en, ok := s.partOf(r, v)
	mm, ss, okT := strings.Cut(strings.TrimSpace(r.PostFormValue("at")), ":")
	a, e1 := strconv.Atoi(mm)
	b, e2 := strconv.Atoi(ss)
	x := store.TimedAch{TitleID: t.ID, S: sn, E: en, T: a*60 + b, Icon: clip(strings.TrimSpace(r.PostFormValue("icon")), 8),
		Title: clip(strings.TrimSpace(r.PostFormValue("name")), 80), Desc: clip(strings.TrimSpace(r.PostFormValue("desc")), 200)}
	switch {
	case !ok:
		s.adminTimedPage(w, r, v, "Выберите сеттинг и серию.", http.StatusUnprocessableEntity)
		return
	case !okT || e1 != nil || e2 != nil || a < 0 || b < 0 || b > 59:
		s.adminTimedPage(w, r, v, "Время — в виде мм:сс, например 23:00.", http.StatusUnprocessableEntity)
		return
	case x.Icon == "" || x.Title == "":
		s.adminTimedPage(w, r, v, "Нужны значок и название.", http.StatusUnprocessableEntity)
		return
	}
	if _, err := s.st.AddTimed(x); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, withMsg("/admin/timed", "saved"))
}
