// Forum pages: /forum/, /forum/{id}, /forum/t/{id} and their forms (COMMUNITY_RND §5).
// forum perm: 1 read, 2 reply, 3 start topics; a section's MinLevel is a view level.
package web

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

const (
	postsPerPage = 30
	maxPost      = 10000
)

type sectionView struct {
	store.ForumSection
	Topics, Posts int
	Locked        bool
}

type forumData struct {
	Sections []sectionView
	Perm     int
}

func (s *Server) forumPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	d := &forumData{Perm: v.Perm(perm.Forum)}
	stats := s.st.SectionStats()
	for _, x := range s.st.Sections() {
		c := stats[x.ID]
		d.Sections = append(d.Sections, sectionView{x, c[0], c[1], x.MinLevel > v.Level()})
	}
	s.render(w, r, http.StatusOK, "forum", Page{Title: "Форум", Active: "forum", Crumbs: []Crumb{{Label: "Форум"}}, Data: d})
}

// section loads a section the viewer may enter.
func (s *Server) section(w http.ResponseWriter, r *http.Request, id int64) (*Viewer, store.ForumSection, bool) {
	v := viewerOf(r)
	x, ok := s.st.SectionByID(id)
	if !ok {
		s.notFound(w, r)
		return v, x, false
	}
	if v.Perm(perm.Forum) < 1 {
		s.forbidden(w, r, "Форум доступен после входа.")
		return v, x, false
	}
	if x.MinLevel > v.Level() {
		s.forbidden(w, r, "Раздел доступен с уровня допуска "+strconv.Itoa(x.MinLevel)+".")
		return v, x, false
	}
	return v, x, true
}

type topicRow struct {
	store.TopicStat
	Author string
}

type sectionData struct {
	S      store.ForumSection
	Topics []topicRow
	CanNew bool
	Why    string // why a topic cannot be started
	Errors []string
	Title  string
	Text   string
}

func canStartTopic(v *Viewer, x store.ForumSection) (bool, string) {
	switch {
	case v.User == nil:
		return false, "Создавать темы могут пользователи с подтверждённой почтой."
	case x.StaffNew && !v.Staff():
		return false, "Темы в этом разделе создают сотрудники."
	case v.Perm(perm.Forum) < 3:
		return false, "Создавать темы могут пользователи с подтверждённой почтой."
	}
	return true, ""
}

func (s *Server) sectionPage(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, x, ok := s.section(w, r, id)
	if !ok {
		return
	}
	s.renderSection(w, r, v, x, http.StatusOK, &sectionData{})
}

func (s *Server) renderSection(w http.ResponseWriter, r *http.Request, v *Viewer, x store.ForumSection, status int, d *sectionData) {
	d.S = x
	d.CanNew, d.Why = canStartTopic(v, x)
	for _, t := range s.st.Topics(x.ID) {
		u, _ := s.st.UserByID(t.UserID)
		d.Topics = append(d.Topics, topicRow{t, u.Login})
	}
	s.render(w, r, status, "forumsection", Page{Title: x.Title, Active: "forum", Crumbs: []Crumb{{"Форум", "/forum/"}, {Label: x.Title}}, Data: d})
}

// postText normalises and checks a post body.
func postText(r *http.Request) (string, bool) {
	t := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))
	n := utf8.RuneCountInString(t)
	return t, n > 0 && n <= maxPost && utf8.ValidString(t)
}

func (s *Server) newTopic(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, x, ok := s.section(w, r, id)
	if !ok {
		return
	}
	if can, why := canStartTopic(v, x); !can {
		s.forbidden(w, r, why)
		return
	}
	d := &sectionData{Title: strings.TrimSpace(r.PostFormValue("title"))}
	text, okText := postText(r)
	d.Text = text
	if n := utf8.RuneCountInString(d.Title); n < 3 || n > 120 || !utf8.ValidString(d.Title) {
		d.Errors = append(d.Errors, "Заголовок: от 3 до 120 знаков.")
	}
	if !okText {
		d.Errors = append(d.Errors, "Сообщение: от 1 до "+strconv.Itoa(maxPost)+" знаков.")
	}
	if len(d.Errors) > 0 {
		s.renderSection(w, r, v, x, http.StatusUnprocessableEntity, d)
		return
	}
	if !s.postLimit.Allow("c" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	t, _, err := s.st.NewTopic(store.Topic{SectionID: x.ID, UserID: v.ID(), Title: d.Title}, text)
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/forum/t/"+strconv.FormatInt(t.ID, 10)+"?m=topic-created")
}

type postView struct {
	store.Post
	N        int // number in the topic
	Login    string
	Role     string
	Verified bool
}

type topicData struct {
	T        store.Topic
	S        store.ForumSection
	Posts    []postView
	Page     int
	Pages    []int
	CanReply bool
	Why      string
	Staff    bool
	Text     string
	Error    string
}

func (s *Server) topic(w http.ResponseWriter, r *http.Request) (*Viewer, store.Topic, store.ForumSection, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	t, ok := s.st.TopicByID(id)
	if !ok {
		s.notFound(w, r)
		return nil, t, store.ForumSection{}, false
	}
	v, x, ok := s.section(w, r, t.SectionID)
	return v, t, x, ok
}

func (s *Server) topicPage(w http.ResponseWriter, r *http.Request) {
	v, t, x, ok := s.topic(w, r)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	s.renderTopic(w, r, v, t, x, max(page, 1), http.StatusOK, &topicData{})
}

func (s *Server) renderTopic(w http.ResponseWriter, r *http.Request, v *Viewer, t store.Topic, x store.ForumSection, page, status int, d *topicData) {
	d.T, d.S, d.Staff = t, x, v.Staff()
	posts, n := s.st.Posts(t.ID, v.ID(), v.Staff(), (page-1)*postsPerPage, postsPerPage)
	pages := max(1, (n+postsPerPage-1)/postsPerPage)
	if page > pages {
		page = pages
		posts, _ = s.st.Posts(t.ID, v.ID(), v.Staff(), (page-1)*postsPerPage, postsPerPage)
	}
	d.Page = page
	if pages > 1 {
		for i := 1; i <= pages; i++ {
			d.Pages = append(d.Pages, i)
		}
	}
	users := map[int64]store.User{}
	for i, p := range posts {
		u, ok := users[p.UserID]
		if !ok {
			u, _ = s.st.UserByID(p.UserID)
			users[p.UserID] = u
		}
		d.Posts = append(d.Posts, postView{p, (page-1)*postsPerPage + i + 1, u.Login, perm.Info(perm.Role(u.Role)).Label, u.Verified})
	}
	switch {
	case t.Closed:
		d.Why = "Тема закрыта."
	case v.User == nil || v.Perm(perm.Forum) < 2:
		d.Why = "Отвечать могут зарегистрированные пользователи."
	default:
		d.CanReply = true
	}
	s.render(w, r, status, "topic", Page{Title: t.Title, Active: "forum",
		Crumbs: []Crumb{{"Форум", "/forum/"}, {x.Title, "/forum/" + strconv.FormatInt(x.ID, 10)}, {Label: t.Title}}, Data: d})
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request) {
	v, t, x, ok := s.topic(w, r)
	if !ok {
		return
	}
	if v.User == nil || v.Perm(perm.Forum) < 2 {
		s.forbidden(w, r, "Отвечать могут зарегистрированные пользователи.")
		return
	}
	if t.Closed {
		s.forbidden(w, r, "Тема закрыта.")
		return
	}
	text, ok := postText(r)
	if !ok {
		s.renderTopic(w, r, v, t, x, 1<<20, http.StatusUnprocessableEntity, &topicData{Text: text, Error: "Сообщение: от 1 до " + strconv.Itoa(maxPost) + " знаков."})
		return
	}
	if !s.postLimit.Allow("c" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	p, err := s.st.AddPost(store.Post{TopicID: t.ID, UserID: v.ID(), Text: text})
	if err != nil {
		http.Error(w, "Не удалось ответить: тема закрыта или удалена.", http.StatusConflict)
		return
	}
	s.notify(v.ID(), t.UserID, store.NotifReply, v.Name()+" ответил(а) в теме «"+t.Title+"»: «"+clip(text, 80)+"»",
		"/forum/t/"+strconv.FormatInt(t.ID, 10)+"#p"+strconv.FormatInt(p.ID, 10))
	_, n := s.st.Posts(t.ID, v.ID(), v.Staff(), 0, 0)
	page := (n + postsPerPage - 1) / postsPerPage
	redirect(w, r, "/forum/t/"+strconv.FormatInt(t.ID, 10)+"?page="+strconv.Itoa(page)+"&m=replied#p"+strconv.FormatInt(p.ID, 10))
}

// topicMod handles POST /forum/t/{id}/mod: pin, unpin, close, open (staff).
func (s *Server) topicMod(w http.ResponseWriter, r *http.Request) {
	v, t, _, ok := s.topic(w, r)
	if !ok {
		return
	}
	if !v.Staff() {
		s.forbidden(w, r, "Темами управляют сотрудники.")
		return
	}
	switch r.PostFormValue("action") {
	case "pin":
		t.Pinned = true
	case "unpin":
		t.Pinned = false
	case "close":
		t.Closed = true
	case "open":
		t.Closed = false
	default:
		http.Error(w, "bad action", http.StatusBadRequest)
		return
	}
	if err := s.st.PutTopic(t); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/forum/t/"+strconv.FormatInt(t.ID, 10)+"?m=saved")
}

// postMod handles POST /forum/p/{id}/mod: hide or show a post (staff).
func (s *Server) postMod(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if !v.Staff() {
		s.forbidden(w, r, "Скрывать сообщения могут сотрудники.")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	p, err := s.st.SetPostHidden(id, r.PostFormValue("action") == "hide", v.ID())
	if err != nil {
		s.notFound(w, r)
		return
	}
	redirect(w, r, "/forum/t/"+strconv.FormatInt(p.TopicID, 10)+"?m=saved#p"+strconv.FormatInt(p.ID, 10))
}
