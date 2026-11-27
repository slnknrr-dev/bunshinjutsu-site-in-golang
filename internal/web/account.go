package web

import (
	"errors"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/mail"
	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

const (
	tokConfirm = "confirm"
	tokReset   = "reset"
	confirmTTL = 24 * time.Hour
	resetTTL   = 2 * time.Hour
	minPass    = 8
	maxPass    = 256
)

var loginRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,32}$`)

type authForm struct {
	Login, Email string
	Token        string
	Back         string
	Errors       []string
}

func (s *Server) authPage(w http.ResponseWriter, r *http.Request, code int, name, title string, d any) {
	s.render(w, r, code, name, Page{Title: title, Data: d})
}

func (s *Server) limited(w http.ResponseWriter, r *http.Request) bool {
	if s.authLimit.Allow(clientIP(r)) {
		return false
	}
	http.Error(w, "Слишком много попыток. Попробуйте через несколько минут.", http.StatusTooManyRequests)
	return true
}

// ---------- registration ----------

func (s *Server) registerForm(w http.ResponseWriter, r *http.Request) {
	if viewerOf(r).User != nil {
		redirect(w, r, "/account")
		return
	}
	s.authPage(w, r, 200, "register", "Регистрация", &authForm{})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if s.limited(w, r) {
		return
	}
	f := &authForm{Login: strings.TrimSpace(r.PostFormValue("login")), Email: strings.TrimSpace(r.PostFormValue("email"))}
	pw, pw2 := r.PostFormValue("password"), r.PostFormValue("password2")
	if !loginRe.MatchString(f.Login) {
		f.Errors = append(f.Errors, "Логин: 3–32 символа, латиница, цифры и «_».")
	}
	if a, err := netmail.ParseAddress(f.Email); err != nil || a.Address != f.Email || len(f.Email) > 254 {
		f.Errors = append(f.Errors, "Проверьте адрес почты.")
	}
	if n := len([]rune(pw)); n < minPass || n > maxPass {
		f.Errors = append(f.Errors, "Пароль: от 8 символов.")
	} else if pw != pw2 {
		f.Errors = append(f.Errors, "Пароли не совпадают.")
	}
	if r.PostFormValue("rules") == "" {
		f.Errors = append(f.Errors, "Нужно принять правила сайта.")
	}
	if len(f.Errors) > 0 {
		s.authPage(w, r, http.StatusUnprocessableEntity, "register", "Регистрация", f)
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	// the web form never grants a role: administrators come from the command line (AUTH_RND)
	u, err := s.st.CreateUser(store.User{Login: f.Login, Email: f.Email, PassHash: hash, Role: string(perm.User)})
	if errors.Is(err, store.ErrConflict) {
		f.Errors = append(f.Errors, "Логин или почта уже заняты.")
		s.authPage(w, r, http.StatusConflict, "register", "Регистрация", f)
		return
	}
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	s.sendConfirm(u)
	if err := s.startSession(w, r, u); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/register/sent")
}

func (s *Server) sendConfirm(u store.User) {
	tok, hash := auth.NewToken()
	s.st.DeleteTokensOf(u.ID, tokConfirm)
	if err := s.st.PutToken(store.Token{Hash: hash, Kind: tokConfirm, UserID: u.ID, Expires: s.st.Now().Add(confirmTTL).UTC()}); err != nil {
		slog.Error("token", "err", err)
		return
	}
	s.sendMail(mail.Message{
		To:      u.Email,
		Subject: "Подтвердите почту — " + s.siteName(),
		Text: "Здравствуйте, " + u.Login + "!\n\nЧтобы подтвердить адрес, откройте ссылку:\n" +
			s.cfg.BaseURL + "/confirm?token=" + tok + "\n\nСсылка действует 24 часа. Если вы не регистрировались, просто удалите письмо.\n",
	})
}

// sendMail never blocks the request on a slow SMTP server.
func (s *Server) sendMail(m mail.Message) {
	go func() {
		if err := s.mail.Send(m); err != nil {
			slog.Error("mail", "to", m.To, "err", err)
		}
	}()
}

func (s *Server) registerSent(w http.ResponseWriter, r *http.Request) {
	s.authPage(w, r, 200, "mailsent", "Проверьте почту", "confirm")
}

func (s *Server) confirmForm(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if !s.st.TokenValid(auth.HashToken(tok), tokConfirm) {
		s.authPage(w, r, http.StatusGone, "tokenbad", "Ссылка устарела", "confirm")
		return
	}
	s.authPage(w, r, 200, "confirm", "Подтверждение почты", &authForm{Token: tok})
}

func (s *Server) confirm(w http.ResponseWriter, r *http.Request) {
	tk, ok, err := s.st.TakeToken(auth.HashToken(r.PostFormValue("token")), tokConfirm)
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	u, found := s.st.UserByID(tk.UserID)
	if !ok || !found {
		s.authPage(w, r, http.StatusGone, "tokenbad", "Ссылка устарела", "confirm")
		return
	}
	u.Verified = true
	if u.Role == string(perm.User) {
		u.Role = string(perm.Verified)
	}
	if err := s.st.PutUser(u); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	if viewerOf(r).User == nil {
		redirect(w, r, "/login?m=confirmed")
		return
	}
	redirect(w, r, "/account?m=confirmed")
}

// ---------- login / logout ----------

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	if viewerOf(r).User != nil {
		redirect(w, r, "/")
		return
	}
	s.authPage(w, r, 200, "login", "Вход", &authForm{Back: safeBack(r.URL.Query().Get("back"), "")})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if s.limited(w, r) {
		return
	}
	login, pw := strings.TrimSpace(r.PostFormValue("login")), r.PostFormValue("password")
	f := &authForm{Login: login, Back: safeBack(r.PostFormValue("back"), "")}
	u, ok := s.st.UserByLogin(login)
	if !ok {
		u, ok = s.st.UserByEmail(login)
	}
	if !ok {
		auth.BurnTime(pw)
		f.Errors = []string{"Неверный логин или пароль."}
		s.authPage(w, r, http.StatusUnauthorized, "login", "Вход", f)
		return
	}
	good, rehash, err := auth.CheckPassword(u.PassHash, pw)
	if err != nil || !good {
		f.Errors = []string{"Неверный логин или пароль."}
		s.authPage(w, r, http.StatusUnauthorized, "login", "Вход", f)
		return
	}
	if u.Banned {
		f.Errors = []string{"Аккаунт заблокирован."}
		s.authPage(w, r, http.StatusForbidden, "login", "Вход", f)
		return
	}
	if rehash {
		if h, err := auth.HashPassword(pw); err == nil {
			u.PassHash = h
			s.st.PutUser(u)
		}
	}
	if v := viewerOf(r); v.Session != "" { // drop a previous session on this browser
		s.st.DeleteSession(v.Session)
	}
	if err := s.startSession(w, r, u); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, safeBack(f.Back, "/?m=login"))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if v := viewerOf(r); v.Session != "" {
		s.st.DeleteSession(v.Session)
	}
	s.clearSession(w)
	redirect(w, r, "/?m=bye")
}

// ---------- password reset ----------

func (s *Server) forgotForm(w http.ResponseWriter, r *http.Request) {
	s.authPage(w, r, 200, "forgot", "Восстановление пароля", &authForm{})
}

func (s *Server) forgot(w http.ResponseWriter, r *http.Request) {
	if s.limited(w, r) {
		return
	}
	// Same answer whether or not the address exists: no account enumeration.
	if u, ok := s.st.UserByEmail(strings.TrimSpace(r.PostFormValue("email"))); ok && !u.Banned {
		tok, hash := auth.NewToken()
		s.st.DeleteTokensOf(u.ID, tokReset)
		if err := s.st.PutToken(store.Token{Hash: hash, Kind: tokReset, UserID: u.ID, Expires: s.st.Now().Add(resetTTL).UTC()}); err == nil {
			s.sendMail(mail.Message{
				To:      u.Email,
				Subject: "Сброс пароля — " + s.siteName(),
				Text: "Здравствуйте, " + u.Login + "!\n\nКто-то (надеемся, вы) запросил сброс пароля. Новый пароль можно задать по ссылке:\n" +
					s.cfg.BaseURL + "/reset?token=" + tok + "\n\nСсылка действует 2 часа. Если это были не вы — ничего не делайте, пароль останется прежним.\n",
			})
		}
	}
	s.authPage(w, r, 200, "mailsent", "Проверьте почту", "reset")
}

func (s *Server) resetForm(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if !s.st.TokenValid(auth.HashToken(tok), tokReset) {
		s.authPage(w, r, http.StatusGone, "tokenbad", "Ссылка устарела", "reset")
		return
	}
	s.authPage(w, r, 200, "reset", "Новый пароль", &authForm{Token: tok})
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	if s.limited(w, r) {
		return
	}
	tok := r.PostFormValue("token")
	pw, pw2 := r.PostFormValue("password"), r.PostFormValue("password2")
	f := &authForm{Token: tok}
	if n := len([]rune(pw)); n < minPass || n > maxPass {
		f.Errors = append(f.Errors, "Пароль: от 8 символов.")
	} else if pw != pw2 {
		f.Errors = append(f.Errors, "Пароли не совпадают.")
	}
	if len(f.Errors) > 0 {
		s.authPage(w, r, http.StatusUnprocessableEntity, "reset", "Новый пароль", f)
		return
	}
	tk, ok, err := s.st.TakeToken(auth.HashToken(tok), tokReset)
	u, found := s.st.UserByID(tk.UserID)
	if err != nil || !ok || !found {
		s.authPage(w, r, http.StatusGone, "tokenbad", "Ссылка устарела", "reset")
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	u.PassHash = hash
	u.Verified = true // the link proves access to the mailbox
	if u.Role == string(perm.User) {
		u.Role = string(perm.Verified)
	}
	if err := s.st.PutUser(u); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	s.st.DeleteSessionsOf(u.ID, "")
	s.clearSession(w)
	redirect(w, r, "/login?m=reset")
}

// ---------- account ----------

type accountData struct {
	U        store.User
	Sessions []sessionView
	Comments map[string]int
	Errors   []string
	Notif    []notifPref
}

type sessionView struct {
	store.Session
	Current bool
}

func (s *Server) requireUser(w http.ResponseWriter, r *http.Request) *Viewer {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.Path)
		return nil
	}
	return v
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, v *Viewer, code int, errs []string) {
	d := &accountData{U: *v.User, Comments: s.st.CommentsBy(v.ID()), Errors: errs, Notif: notifPrefs(v.User)}
	for _, x := range s.st.SessionsOf(v.ID()) {
		d.Sessions = append(d.Sessions, sessionView{x, x.Hash == v.Session})
	}
	s.render(w, r, code, "account", Page{Title: "Настройки аккаунта", Crumbs: []Crumb{{Label: "Настройки аккаунта"}}, Active: "me", Data: d})
}

func (s *Server) account(w http.ResponseWriter, r *http.Request) {
	if v := s.requireUser(w, r); v != nil {
		s.accountPage(w, r, v, 200, nil)
	}
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	v := s.requireUser(w, r)
	if v == nil || s.limited(w, r) {
		return
	}
	cur, pw, pw2 := r.PostFormValue("current"), r.PostFormValue("password"), r.PostFormValue("password2")
	var errs []string
	if ok, _, _ := auth.CheckPassword(v.User.PassHash, cur); !ok {
		errs = append(errs, "Текущий пароль указан неверно.")
	}
	if n := len([]rune(pw)); n < minPass || n > maxPass {
		errs = append(errs, "Новый пароль: от 8 символов.")
	} else if pw != pw2 {
		errs = append(errs, "Новые пароли не совпадают.")
	}
	if len(errs) > 0 {
		s.accountPage(w, r, v, http.StatusUnprocessableEntity, errs)
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	u := *v.User
	u.PassHash = hash
	if err := s.st.PutUser(u); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	s.st.DeleteSessionsOf(u.ID, v.Session)
	redirect(w, r, "/account?m=pw")
}

func (s *Server) resendConfirm(w http.ResponseWriter, r *http.Request) {
	v := s.requireUser(w, r)
	if v == nil || s.limited(w, r) {
		return
	}
	if !v.User.Verified {
		s.sendConfirm(*v.User)
	}
	redirect(w, r, "/account?m=resent")
}

// endSessions ends one session (field "s" = its hash) or all others ("all").
func (s *Server) endSessions(w http.ResponseWriter, r *http.Request) {
	v := s.requireUser(w, r)
	if v == nil {
		return
	}
	if h := r.PostFormValue("s"); h != "" && h != "all" {
		for _, x := range s.st.SessionsOf(v.ID()) {
			if x.Hash == h && h != v.Session {
				s.st.DeleteSession(h)
			}
		}
	} else {
		s.st.DeleteSessionsOf(v.ID(), v.Session)
	}
	redirect(w, r, "/account?m=sessions")
}

// ---------- public profile ----------

type profileData struct {
	U        store.User
	Comments map[string]int
	Latest   []commentLink
	Reviews  []modReview
	Colls    []collCard
	Follow   followInfo
	Ach      *achData
}

type commentLink struct {
	store.Comment
	Href, Title string
}

func (s *Server) profile(w http.ResponseWriter, r *http.Request) {
	u, ok := s.st.UserByLogin(r.PathValue("login"))
	if !ok {
		s.notFound(w, r)
		return
	}
	d := &profileData{U: u, Comments: s.st.CommentsBy(u.ID)}
	for _, c := range s.st.Latest(500) {
		if c.UserID != u.ID {
			continue
		}
		if t, ok := s.threadTitle(c.Thread); ok && viewerOf(r).CanView(t) {
			d.Latest = append(d.Latest, commentLink{c, s.threadURL(c.Thread, t), t.Title})
		}
		if len(d.Latest) == 10 {
			break
		}
	}
	v := viewerOf(r)
	for _, x := range s.st.ReviewsBy(u.ID, false) {
		if t, ok := s.st.TitleByID(x.TitleID); ok && v.Sees(&t) {
			d.Reviews = append(d.Reviews, modReview{View: s.reviewView(v, x), Title: t.Title, Href: titleURL(t)})
		}
	}
	for _, c := range s.st.Collections(u.ID) {
		if canSeeColl(v, c) {
			d.Colls = append(d.Colls, s.collCard(v, c))
		}
	}
	d.Follow = s.follow(v, "u:"+strconv.FormatInt(u.ID, 10), "/u/"+u.Login)
	d.Ach = s.profileAchievements(v, u)
	s.render(w, r, 200, "profile", Page{Title: u.Login, Crumbs: []Crumb{{Label: u.Login}}, Data: d})
}

// threadURL turns "t3s1e2" into the page URL of that thread.
func (s *Server) threadURL(thread string, t *store.Title) string {
	u := titleURL(*t)
	i := strings.IndexByte(thread, 's')
	if i < 0 {
		return u
	}
	sPart, ePart, _ := strings.Cut(thread[i+1:], "e")
	u += "season-" + sPart + "/"
	if ePart != "" {
		u += "episode-" + ePart
	}
	return u
}
