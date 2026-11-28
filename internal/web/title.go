package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

var epNames = []string{"Пролог", "Встреча", "Чужое письмо", "Дождь", "Старый мост", "Тишина", "Признание", "Утро", "Перекрёсток", "Двойная тень", "Фонарь", "Последний поезд"}

func epTitle(t *store.Title, s, e int) string { return epNames[(int(t.ID)+s*3+e)%len(epNames)] }

// titleRoutes dispatches /{kind}/…:
//
//	/{kind}/                          catalogue of that kind
//	/{kind}/{slug}/                   setting
//	/{kind}/{slug}/season-N/          season (jutsu-like intermediate page)
//	/{kind}/{slug}/season-N/episode-M episode
func (s *Server) titleRoutes(w http.ResponseWriter, r *http.Request) {
	kind := store.Kind(r.PathValue("kind"))
	if !kind.Valid() {
		s.notFound(w, r)
		return
	}
	rest := r.PathValue("rest")
	if rest == "" {
		s.catalogPage(w, r, scope{Kind: kind, Heading: kindPlural[kind], Active: string(kind)})
		return
	}
	parts := strings.Split(rest, "/")
	t, ok := s.st.TitleBySlug(parts[0])
	if !ok {
		s.notFound(w, r)
		return
	}
	if !viewerOf(r).Sees(&t) {
		s.notFound(w, r)
		return
	}
	if t.Kind != kind { // canonical URL
		http.Redirect(w, r, titleURL(t)+strings.Join(parts[1:], "/"), http.StatusMovedPermanently)
		return
	}
	if len(parts) > 2 && s.titleRefRoute(w, r, &t, parts) {
		return
	}
	switch {
	case len(parts) == 1:
		http.Redirect(w, r, titleURL(t), http.StatusMovedPermanently)
	case len(parts) == 2 && parts[1] == "":
		s.settingPage(w, r, &t)
	case len(parts) == 2 && parts[1] == "edit":
		s.editForm(w, r, &t)
	case len(parts) == 2 && parts[1] == "upload":
		s.uploadPage(w, r, &t, http.StatusOK, "", nil)
	case len(parts) == 2 && parts[1] == "history":
		s.history(w, r, &t, "")
	case len(parts) == 2 || len(parts) == 3:
		sn, ok := cutNum(parts[1], "season-")
		if !ok {
			s.notFound(w, r)
			return
		}
		if len(parts) == 2 {
			http.Redirect(w, r, titleURL(t)+parts[1]+"/", http.StatusMovedPermanently)
			return
		}
		if parts[2] == "" {
			s.seasonPage(w, r, &t, sn)
			return
		}
		en, ok := cutNum(parts[2], "episode-")
		if !ok {
			s.notFound(w, r)
			return
		}
		s.episodePage(w, r, &t, sn, en)
	default:
		s.notFound(w, r)
	}
}

func cutNum(s, prefix string) (int, bool) {
	v, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n > 0
}

func titleCrumbs(t *store.Title) []Crumb {
	return []Crumb{{kindPlural[t.Kind], "/" + string(t.Kind) + "/"}, {t.Title, titleURL(*t)}}
}

// ---------- setting ----------

type settingData struct {
	T        *store.Title
	Alt      bool
	Aired    int
	Total    int
	Preset   perm.Preset
	Edit     perm.EditRight
	Lead     leadInfo
	Credits  *creditsView
	Similar  []store.Title
	Video    *playerData
	Comments *commentsData
	Vote     voteInfo
	Reviews  *reviewsData
	Colls    *collBox
	Follow   followInfo
}

func (s *Server) settingPage(w http.ResponseWriter, r *http.Request, t *store.Title) {
	s.settingPageWith(w, r, t, http.StatusOK, nil)
}

// settingPageWith renders the setting page; mod adjusts the data (a form error, the posted text).
func (s *Server) settingPageWith(w http.ResponseWriter, r *http.Request, t *store.Title, status int, mod func(*settingData)) {
	v := viewerOf(r)
	d := &settingData{T: t, Alt: r.URL.Query().Get("layout") == "alt", Preset: perm.PresetByID(t.EditPreset)}
	d.Aired, d.Total = t.AiredEpisodes()
	d.Edit = perm.CanEdit(v.Role, d.Preset)
	d.Lead = s.leadInfo(v, t)
	d.Credits = s.creditsView(v, t)
	d.Vote = s.voteInfo(v, t)
	d.Reviews = s.reviews(v, t)
	d.Follow = s.follow(v, "t:"+strconv.FormatInt(t.ID, 10), titleURL(*t))
	cb := s.collBox(v, t)
	d.Colls = &cb
	if d.Alt {
		d.Vote.Back += "?layout=alt"
	}
	for _, x := range s.refsBase().list {
		if x.Kind == t.Kind && x.ID != t.ID {
			d.Similar = append(d.Similar, *x)
			if len(d.Similar) == 5 {
				break
			}
		}
	}
	if len(t.Seasons) == 0 {
		d.Video = s.player(r, v, t, 0, 0, t.Title)
	}
	d.Comments = s.comments(r, store.ThreadKey(t.ID, 0, 0))
	p := Page{Title: t.Title + " (" + strconv.Itoa(t.Year) + ")", Active: string(t.Kind), Crumbs: titleCrumbs(t)[:1], Data: d, Desc: t.Description, OGType: ogKind(t), Image: s.picMain(store.PicTitle, t.Slug)}
	p.Crumbs = append(p.Crumbs, Crumb{Label: t.Title})
	if mod != nil {
		mod(d)
	}
	s.render(w, r, status, "setting", p)
}

// ---------- season ----------

type seasonData struct {
	T        *store.Title
	S        *store.Season
	Eps      []epLink
	Comments *commentsData
}

type epLink struct {
	N     int
	Name  string
	Aired bool
}

func (s *Server) seasonPage(w http.ResponseWriter, r *http.Request, t *store.Title, sn int) {
	se := t.Season(sn)
	if se == nil {
		s.notFound(w, r)
		return
	}
	d := &seasonData{T: t, S: se, Comments: s.comments(r, store.ThreadKey(t.ID, sn, 0))}
	for e := 1; e <= se.Episodes; e++ {
		d.Eps = append(d.Eps, epLink{e, epTitle(t, sn, e), e <= se.Aired})
	}
	p := Page{Title: t.Title + " — " + strconv.Itoa(sn) + " сезон", Active: string(t.Kind), Crumbs: append(titleCrumbs(t), Crumb{Label: strconv.Itoa(sn) + " сезон"}), Data: d, Desc: t.Description, OGType: "video.tv_show"}
	s.render(w, r, http.StatusOK, "season", p)
}

// ---------- episode ----------

type episodeData struct {
	T          *store.Title
	S          *store.Season
	E          int
	Name       string
	Prev, Next string
	Strip      []epLink
	Video      *playerData
	Comments   *commentsData
}

func (s *Server) episodePage(w http.ResponseWriter, r *http.Request, t *store.Title, sn, en int) {
	se := t.Season(sn)
	if se == nil || en > se.Aired {
		s.notFound(w, r)
		return
	}
	base := titleURL(*t) + "season-" + strconv.Itoa(sn) + "/"
	d := &episodeData{T: t, S: se, E: en, Name: epTitle(t, sn, en)}
	switch {
	case en > 1:
		d.Prev = base + "episode-" + strconv.Itoa(en-1)
	case t.Season(sn-1) != nil:
		d.Prev = titleURL(*t) + "season-" + strconv.Itoa(sn-1) + "/episode-" + strconv.Itoa(t.Season(sn-1).Aired)
	}
	switch {
	case en < se.Aired:
		d.Next = base + "episode-" + strconv.Itoa(en+1)
	case t.Season(sn+1) != nil && t.Season(sn+1).Aired > 0:
		d.Next = titleURL(*t) + "season-" + strconv.Itoa(sn+1) + "/episode-1"
	}
	for e := 1; e <= se.Episodes; e++ {
		d.Strip = append(d.Strip, epLink{N: e, Aired: e <= se.Aired})
	}
	v := viewerOf(r)
	d.Video = s.player(r, v, t, sn, en, strconv.Itoa(sn)+" сезон · "+strconv.Itoa(en)+" серия")
	d.Comments = s.comments(r, store.ThreadKey(t.ID, sn, en))
	p := Page{
		Title:  t.Title + " " + strconv.Itoa(sn) + " сезон " + strconv.Itoa(en) + " серия",
		Active: string(t.Kind),
		Crumbs: append(titleCrumbs(t), Crumb{strconv.Itoa(sn) + " сезон", base}, Crumb{Label: strconv.Itoa(en) + " серия"}),
		Data:   d,
		Desc:   t.Description,
		OGType: "video.episode",
	}
	s.render(w, r, http.StatusOK, "episode", p)
}

// ---------- player ----------

type playerData struct {
	V       *Viewer
	T       *store.Title
	Label   string
	Locked  bool
	Video   videoSrc
	Has     bool
	S, E    int
	Start   int // ?t= seconds (PERSONA moments), else the saved position
	Timed   []map[string]any
	resumed bool
}

// Config is the player's data-hp JSON (static/player.js).
func (p *playerData) Config() string {
	b, _ := json.Marshal(map[string]any{"hls": p.Video.HLS, "mp4": p.Video.MP4, "webm": p.Video.WebM, "start": p.Start,
		"slug": p.T.Slug, "s": p.S, "e": p.E, "title": p.T.Title, "label": p.Label,
		"tid": p.T.ID, "timed": p.Timed, "user": p.V.User != nil, "csrf": p.V.CSRF, "resumed": p.resumed,
		"capture": p.V.User != nil && p.V.Perm(perm.Contribute) >= 1})
	return string(b)
}

func (s *Server) player(r *http.Request, v *Viewer, t *store.Title, sn, en int, label string) *playerData {
	p := &playerData{V: v, T: t, Label: label, Locked: !v.CanView(t), S: sn, E: en}
	if n, err := strconv.Atoi(r.URL.Query().Get("t")); err == nil && n > 0 {
		p.Start = n
	} else if w, ok := s.st.WatchOf(v.ID(), t.ID, sn, en); ok && v.User != nil && w.Pos > 10 && w.Pos < 0.95*w.Dur {
		p.Start, p.resumed = int(w.Pos), true // ACHIEVEMENTS_RND §4
	}
	p.Timed = s.timedFor(v, t, sn, en)
	if !p.Locked {
		p.Video, p.Has = s.findVideo(t.Slug, sn, en)
		p.Video.Poster = "/poster/" + t.Slug + ".svg?wide=1"
	}
	return p
}

// ---------- comments ----------

const maxComment = 4000

type commentsData struct {
	Thread  string
	Back    string
	Perm    int // 0 none, 1 premoderated, 2 free
	Count   int
	Items   []commentView
	Pending int // own pending comments shown
}

type commentView struct {
	store.Comment
	Login    string
	Role     string
	Verified bool
	Replies  []commentView
}

func (s *Server) comments(r *http.Request, thread string) *commentsData {
	v := viewerOf(r)
	list := s.st.Thread(thread, v.ID(), v.Staff())
	d := &commentsData{Thread: thread, Back: r.URL.Path, Perm: v.Perm(perm.Comment), Count: len(list)}
	users := map[int64]store.User{}
	view := func(c store.Comment) commentView {
		u, ok := users[c.UserID]
		if !ok {
			u, _ = s.st.UserByID(c.UserID)
			users[c.UserID] = u
		}
		if c.Status == store.CommentPending {
			d.Pending++
		}
		return commentView{Comment: c, Login: u.Login, Role: u.Role, Verified: u.Verified}
	}
	idx := map[int64]int{}
	for _, c := range list {
		if c.Parent == 0 {
			idx[c.ID] = len(d.Items)
			d.Items = append(d.Items, view(c))
		}
	}
	for _, c := range list {
		if c.Parent != 0 {
			if i, ok := idx[c.Parent]; ok {
				d.Items[i].Replies = append(d.Items[i].Replies, view(c))
			}
		}
	}
	// newest threads first, replies oldest first
	slices.Reverse(d.Items)
	return d
}

// threadTitle resolves a thread key back to its title, so access rules apply.
func (s *Server) threadTitle(thread string) (*store.Title, bool) {
	rest, ok := strings.CutPrefix(thread, "t")
	if !ok {
		return nil, false
	}
	end := strings.IndexAny(rest, "se")
	idStr, tail := rest, ""
	if end >= 0 {
		idStr, tail = rest[:end], rest[end:]
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		return nil, false
	}
	t, ok := s.st.TitleByID(id)
	if !ok {
		return nil, false
	}
	var sn, en int
	if tail != "" {
		sPart, ePart, _ := strings.Cut(strings.TrimPrefix(tail, "s"), "e")
		if sn, err = strconv.Atoi(sPart); err != nil || t.Season(sn) == nil {
			return nil, false
		}
		if ePart != "" {
			if en, err = strconv.Atoi(ePart); err != nil || en < 1 || en > t.Season(sn).Aired {
				return nil, false
			}
		}
	}
	// round-trip check rejects odd spellings like "t01" or "t1e2"
	if store.ThreadKey(t.ID, sn, en) != thread {
		return nil, false
	}
	return &t, true
}

func (s *Server) postComment(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	back := safeBack(r.PostFormValue("back"), "/")
	lvl := v.Perm(perm.Comment)
	if v.User == nil || lvl == 0 {
		s.forbidden(w, r, "Комментировать могут зарегистрированные пользователи.")
		return
	}
	thread := r.PostFormValue("thread")
	t, ok := s.threadTitle(thread)
	if !ok {
		http.Error(w, "unknown thread", http.StatusBadRequest)
		return
	}
	if !v.Sees(t) {
		http.Error(w, "unknown thread", http.StatusBadRequest)
		return
	}
	if !v.CanView(t) {
		s.forbidden(w, r, "Нужен уровень допуска "+strconv.Itoa(t.Access)+".")
		return
	}
	text := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxComment {
		redirect(w, r, back+"#comments")
		return
	}
	if !s.postLimit.Allow("c" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	parent, _ := strconv.ParseInt(r.PostFormValue("parent"), 10, 64)
	status := store.CommentPublished
	if lvl < 2 {
		status = store.CommentPending
	}
	c, err := s.st.AddComment(store.Comment{Thread: thread, UserID: v.ID(), Parent: parent, Text: text, Status: status})
	if err != nil {
		http.Error(w, "Не удалось сохранить комментарий", http.StatusBadRequest)
		return
	}
	if status == store.CommentPublished {
		s.notifyReply(c, back)
	}
	m := "posted"
	if status == store.CommentPending {
		m = "pending"
	}
	redirect(w, r, back+"?m="+m+"#comments")
}

// titlePost dispatches POST /{kind}/{slug}/edit, …/lead, …/lead/leave and …/history/{id}/undo.
func (s *Server) titlePost(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.PathValue("rest"), "/")
	t, ok := s.st.TitleBySlug(parts[0])
	if !ok || string(t.Kind) != r.PathValue("kind") || !viewerOf(r).Sees(&t) {
		s.notFound(w, r)
		return
	}
	if len(parts) > 2 && s.titleRefRoute(w, r, &t, parts) {
		return
	}
	switch {
	case len(parts) == 2 && parts[1] == "vote":
		s.vote(w, r, &t)
	case len(parts) == 2 && parts[1] == "collect":
		// the collection is picked in a select: route it to /collections/{id}/items
		r.SetPathValue("id", r.PostFormValue("coll"))
		s.collectionItems(w, r)
	case len(parts) == 2 && parts[1] == "review":
		s.postReview(w, r, &t)
	case len(parts) == 2 && parts[1] == "lead":
		s.leadApply(w, r, &t)
	case len(parts) == 3 && parts[1] == "lead" && parts[2] == "leave":
		s.leadLeave(w, r, &t)
	case len(parts) == 2 && parts[1] == "upload":
		s.uploadPost(w, r, &t)
	case len(parts) == 2 && parts[1] == "edit":
		s.editSave(w, r, &t)
	case len(parts) == 4 && parts[1] == "history" && parts[3] == "undo":
		id, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			s.notFound(w, r)
			return
		}
		s.undo(w, r, &t, id)
	default:
		s.notFound(w, r)
	}
}
