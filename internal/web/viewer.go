package web

import (
	"context"
	"crypto/subtle"
	"net/http"
	"regexp"
	"strings"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

const (
	sessionCookie = "sid"
	csrfCookie    = "csrf"
	csrfField     = "_csrf"
)

// Viewer is who is looking at the page: a guest or a signed-in user.
type Viewer struct {
	User    *store.User
	Role    perm.Role
	Session string // hash of the session token
	CSRF    string
	Unread  int // unread notifications (FEED_RND §4)
}

func (v *Viewer) Name() string {
	if v.User == nil {
		return ""
	}
	return v.User.Login
}
func (v *Viewer) ID() int64 {
	if v.User == nil {
		return 0
	}
	return v.User.ID
}
func (v *Viewer) Level() int                  { return perm.Level(v.Role) }
func (v *Viewer) Perm(id string) int          { return perm.Value(v.Role, id) }
func (v *Viewer) Can(id string) bool          { return perm.Can(v.Role, id, 1) }
func (v *Viewer) Staff() bool                 { return v.Role.Staff() }
func (v *Viewer) RoleLabel() string           { return perm.Info(v.Role).Label }
func (v *Viewer) CanView(t *store.Title) bool { return t.Access <= v.Level() }

type ctxKey struct{}

func viewerOf(r *http.Request) *Viewer {
	if v, ok := r.Context().Value(ctxKey{}).(*Viewer); ok {
		return v
	}
	return &Viewer{Role: perm.Guest}
}

// roleOf maps a stored user to the effective role.
func roleOf(u *store.User) perm.Role {
	r := perm.Role(u.Role)
	if !r.Valid() || r == perm.Guest {
		r = perm.User
	}
	// an unconfirmed address never gets above "user"
	if !u.Verified && !r.Staff() {
		r = perm.User
	}
	return r
}

func (s *Server) withViewer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := &Viewer{Role: perm.Guest}
		if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			h := auth.HashToken(c.Value)
			if sess, ok := s.st.SessionByHash(h); ok {
				if u, ok := s.st.UserByID(sess.UserID); ok && !u.Banned {
					v.User, v.Role, v.Session = &u, roleOf(&u), h
					v.Unread = s.st.Unread(u.ID)
				}
			}
		}
		// double-submit CSRF token, one per browser
		if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 32 {
			v.CSRF = c.Value
		} else if !isFile(r.URL.Path) {
			// files render no forms; without a cookie their public answers can be kept by a cache (CLI_RND §4)
			v.CSRF, _ = auth.NewToken()
			http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: v.CSRF, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, v)))
	})
}

// uploadPath is the only address whose POST is checked by its handler (uploadPost).
var uploadPath = regexp.MustCompile(`^/[a-z-]+/[^/]+/upload$`)

func isFile(p string) bool {
	return strings.HasPrefix(p, "/static/") || strings.HasPrefix(p, "/poster/") || strings.HasPrefix(p, "/media/") || strings.HasPrefix(p, "/site/") || strings.HasPrefix(p, "/pics/") || p == "/favicon.ico"
}

// csrf rejects state-changing requests whose form token does not match the cookie.
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// an upload is streamed: its handler checks the token as the first field (video.go)
		if r.Method == http.MethodPost && !(uploadPath.MatchString(r.URL.Path) && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")) {
			c, err := r.Cookie(csrfCookie)
			got := r.PostFormValue(csrfField)
			if err != nil || got == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(got)) != 1 {
				http.Error(w, "Форма устарела: обновите страницу и отправьте ещё раз (CSRF).", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// startSession issues a new session cookie for u.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u store.User) error {
	tok, hash := auth.NewToken()
	ttl := time.Duration(s.cfg.SessionDays) * 24 * time.Hour
	now := s.st.Now()
	err := s.st.PutSession(store.Session{
		Hash: hash, UserID: u.ID, Created: now.UTC(), Expires: now.Add(ttl).UTC(),
		Agent: trim(r.UserAgent(), 200), IP: clientIP(r),
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", MaxAge: int(ttl.Seconds()),
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
}

func trim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
