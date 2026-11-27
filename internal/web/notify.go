// Notifications: s.notify is called from the handlers that reply, moderate,
// follow and publish episodes; /notifications lists them (FEED_RND §4).
package web

import (
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"bunshinjutsu/internal/mail"
	"bunshinjutsu/internal/store"
)

// notify tells member uid about something actor did; nobody is told about their own actions.
func (s *Server) notify(actor, uid int64, kind, text, href string) {
	if uid == 0 || uid == actor {
		return
	}
	n, err := s.st.Notify(store.Notification{UserID: uid, Kind: kind, Text: text, Href: safeBack(href, "/")})
	if err != nil {
		slog.Error("notify", "user", uid, "err", err)
		return
	}
	s.mailNotif(n)
}

const episodeMailGap = time.Hour

// mailNotif sends the notification by e-mail when the member wants it and the
// address is confirmed; new episodes of one title go at most once an hour.
func (s *Server) mailNotif(n store.Notification) {
	u, ok := s.st.UserByID(n.UserID)
	if !ok || !u.Verified || u.Banned || !u.WantsMail(n.Kind) {
		return
	}
	if n.Kind == store.NotifEpisode {
		key := strconv.FormatInt(u.ID, 10) + "|" + n.Href
		s.mailMu.Lock()
		last, seen := s.mailLast[key]
		if !seen || n.At.Sub(last) >= episodeMailGap {
			s.mailLast[key] = n.At
		}
		s.mailMu.Unlock()
		if seen && n.At.Sub(last) < episodeMailGap {
			return
		}
	}
	s.sendMail(mail.Message{
		To:      u.Email,
		Subject: notifSubject[n.Kind] + " — " + s.siteName(),
		Text: "Здравствуйте, " + u.Login + "!\n\n" + n.Text + "\n" + s.cfg.BaseURL + n.Href +
			"\n\nКакие уведомления приходят на почту, можно выбрать в настройках: " + s.cfg.BaseURL + "/account#notify\n",
	})
}

var notifSubject = map[string]string{
	store.NotifReply: "Вам ответили", store.NotifModeration: "Решение модерации",
	store.NotifFollow: "Новый подписчик", store.NotifEpisode: "Новая серия", store.NotifAward: "Новая ачивка",
}

// notifyPrefs handles POST /account/notify: which kinds go by e-mail.
func (s *Server) notifyPrefs(w http.ResponseWriter, r *http.Request) {
	v := s.requireUser(w, r)
	if v == nil {
		return
	}
	u := *v.User
	u.NotifMail = map[string]bool{}
	for _, k := range []string{store.NotifReply, store.NotifModeration, store.NotifFollow, store.NotifEpisode, store.NotifAward} {
		u.NotifMail[k] = r.PostFormValue("mail_"+k) == "1"
	}
	if err := s.st.PutUser(u); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/account?m=saved#notify")
}

type notifPref struct {
	Kind, Label string
	Mail        bool
}

func notifPrefs(u *store.User) []notifPref {
	return []notifPref{
		{store.NotifReply, "Ответы на комментарии и в ваших темах", u.WantsMail(store.NotifReply)},
		{store.NotifEpisode, "Новые серии в отслеживаемых сеттингах", u.WantsMail(store.NotifEpisode)},
		{store.NotifModeration, "Решения модерации", u.WantsMail(store.NotifModeration)},
		{store.NotifFollow, "Новые подписчики", u.WantsMail(store.NotifFollow)},
		{store.NotifAward, "Новые ачивки", u.WantsMail(store.NotifAward)},
	}
}

// onFollow: "someone followed you" for member targets.
func (s *Server) onFollow(v *Viewer, target string) {
	id, err := strconv.ParseInt(target[2:], 10, 64)
	if err != nil || target[0] != 'u' {
		return
	}
	text := v.Name() + " подписался(ась) на вас"
	// following again after unfollowing does not ring twice a day
	for _, n := range s.st.Notifications(id) {
		if n.Kind == store.NotifFollow && n.Text == text && s.st.Now().Sub(n.At) < 24*time.Hour {
			return
		}
	}
	s.notify(v.ID(), id, store.NotifFollow, text, "/u/"+v.Name())
}

// commitEdit wraps CommitEdit: when an applied edit raises the number of aired
// episodes, the title's followers hear about it.
func (s *Server) commitEdit(t *store.Title, expect int, r store.Revision, slug string) (store.Title, store.Revision, error) {
	was := -1
	if t != nil && t.ID != 0 {
		if cur, ok := s.st.TitleByID(t.ID); ok {
			was, _ = cur.AiredEpisodes()
		}
	}
	out, rv, err := s.st.CommitEdit(t, expect, r, slug)
	if err == nil && was >= 0 && !out.Draft {
		if now, _ := out.AiredEpisodes(); now > was {
			text := "«" + out.Title + "»: " + Plural(now-was, "вышла", "вышли", "вышло") + " " + strconv.Itoa(now-was) + " " +
				Plural(now-was, "новая серия", "новые серии", "новых серий") + ", всего " + strconv.Itoa(now)
			for _, uid := range s.st.Followers("t:" + strconv.FormatInt(out.ID, 10)) {
				s.notify(r.UserID, uid, store.NotifEpisode, text, titleURL(out))
			}
		}
	}
	return out, rv, err
}

// ---------- pages ----------

var notifTabs = []struct{ ID, Label string }{
	{"all", "Все"}, {"unread", "Непрочитанные"}, {store.NotifReply, "Ответы"}, {store.NotifModeration, "Модерация"},
	{store.NotifEpisode, "Серии"}, {store.NotifFollow, "Подписчики"}, {store.NotifAward, "Ачивки"},
}

var notifIcon = map[string]string{store.NotifReply: "💬", store.NotifModeration: "✓", store.NotifEpisode: "▶", store.NotifFollow: "☺", store.NotifAward: "★"}

type notifRow struct {
	store.NotifView
	Icon string
}

type notifData struct {
	Tab   string
	Tabs  []struct{ ID, Label string }
	Items []notifRow
}

func (s *Server) notificationsPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back=/notifications")
		return
	}
	d := &notifData{Tab: r.URL.Query().Get("f"), Tabs: notifTabs}
	if !slices.ContainsFunc(notifTabs, func(t struct{ ID, Label string }) bool { return t.ID == d.Tab }) {
		d.Tab = "all"
	}
	for _, n := range s.st.Notifications(v.ID()) {
		if d.Tab == "all" || (d.Tab == "unread" && !n.Read) || n.Kind == d.Tab {
			d.Items = append(d.Items, notifRow{n, notifIcon[n.Kind]})
		}
	}
	s.render(w, r, http.StatusOK, "notifications", Page{Title: "Уведомления", Active: "me", Crumbs: []Crumb{{Label: "Уведомления"}}, Data: d})
}

// openNotification handles GET /notifications/{id}: marks it read and follows its link.
func (s *Server) openNotification(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back=/notifications")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	n, ok := s.st.NotificationByID(id)
	if !ok || n.UserID != v.ID() {
		s.notFound(w, r)
		return
	}
	s.st.MarkRead(v.ID(), id)
	redirect(w, r, safeBack(n.Href, "/notifications"))
}

func (s *Server) readAllNotifications(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login")
		return
	}
	if err := s.st.MarkAllRead(v.ID()); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/notifications?m=read")
}

// notifyReply tells the author of the parent comment about a published reply.
func (s *Server) notifyReply(c store.Comment, page string) {
	if c.Parent == 0 {
		return
	}
	p, ok := s.st.CommentByID(c.Parent)
	if !ok {
		return
	}
	u, _ := s.st.UserByID(c.UserID)
	s.notify(c.UserID, p.UserID, store.NotifReply, u.Login+" ответил(а) на ваш комментарий: «"+clip(c.Text, 80)+"»", page+"#c"+strconv.FormatInt(c.ID, 10))
}

// notifyDecision tells an author that staff accepted or rejected their work.
func (s *Server) notifyDecision(by, author int64, accepted bool, what, note, href string) {
	text := what + ": принято"
	if !accepted {
		text = what + ": отклонено"
	}
	if note != "" {
		text += " — " + clip(note, 120)
	}
	s.notify(by, author, store.NotifModeration, text, href)
	if accepted {
		s.checkAwards(author) // an accepted review or edit may complete an achievement
	}
}

// refHref is the page of a reference edit's record.
func (s *Server) refHref(rv store.RefRev) string {
	switch rv.Entity {
	case store.RefPerson:
		return "/p/" + rv.Key
	case store.RefStudio:
		return "/studio/" + rv.Key
	case store.RefCharacter:
		return "/c/" + rv.Key
	}
	if t, ok := s.st.TitleByID(rv.TitleID); ok {
		return titleURL(t)
	}
	return "/"
}
