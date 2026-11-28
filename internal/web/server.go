// Package web is the HTTP front-end: routing, sessions, CSRF, templates and handlers.
package web

import (
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/mail"
	"bunshinjutsu/internal/media"
	"bunshinjutsu/internal/relay"
	"bunshinjutsu/internal/store"
)

//go:embed templates static
var assets embed.FS

type Server struct {
	cfg    config.Config
	st     *store.Store
	mail   mail.Mailer
	tpl    *templates
	static http.Handler
	media  string // media root directory
	secure bool   // set Secure on cookies

	authLimit *auth.Limiter // login / register / forgot / reset, per IP
	postLimit *auth.Limiter // comments, per user

	mailMu   sync.Mutex
	mailLast map[string]time.Time // "uid|href" -> last episode e-mail (notify.go)

	rk refKinds  // reference edit kinds (refkinds.go)
	rc refsCache // reference data per Store.RefsGen (people.go)

	tc       transcoder // nil: video processing is off (video.go)
	wake     chan struct{}
	progMu   sync.Mutex
	prog     map[int64]float64     // upload ID -> 0…1 while transcoding
	refKinds map[string]refHandler // the same, by store.Ref* for moderation
}

func New(cfg config.Config, st *store.Store, m mail.Mailer) (*Server, error) {
	sub, _ := fs.Sub(assets, "static")
	s := &Server{
		cfg: cfg, st: st, mail: m, mailLast: map[string]time.Time{},
		static:    http.StripPrefix("/static/", http.FileServerFS(sub)),
		media:     cfg.MediaDir(),
		secure:    cfg.TLSCert != "" || strings.HasPrefix(cfg.BaseURL, "https://"),
		authLimit: auth.NewLimiter(20, 10*time.Minute),
		postLimit: auth.NewLimiter(10, time.Minute),
	}
	s.rk = s.newRefKinds()
	tpl, err := loadTemplates(assets, template.FuncMap{"icons": s.icons, "picCredit": s.picCredit})
	if err != nil {
		return nil, err
	}
	s.tpl = tpl
	s.wake, s.prog = make(chan struct{}, 1), map[int64]float64{}
	// video is required unless bypassed: a missing ffmpeg stops serve with advice (VIDEO_RND §9)
	if cfg.FFmpeg != media.Bypass {
		tools, err := media.Locate(cfg.FFmpeg)
		if err != nil {
			return nil, err
		}
		if cfg.Video.WebM && (tools.WebMVideo == "" || tools.WebMAudio == "") {
			return nil, errors.New("-webm: в сборке ffmpeg нет кодировщика VP9 / VP8 или Opus")
		}
		s.tc = tools
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request)) { mux.HandleFunc(pattern, fn) }

	// catalogue
	h("GET /{$}", s.home)
	h("GET /catalog/{$}", s.catalog)
	h("GET /adapted-from-manga/{$}", s.mangaCatalog)
	h("GET /search", s.searchPage)
	h("GET /random", s.random)
	h("GET /{kind}/{rest...}", s.titleRoutes) // /{kind}/, /{kind}/{slug}/, …/season-N/, …/episode-M
	h("POST /comment", s.postComment)
	h("POST /{kind}/{rest...}", s.titlePost) // …/edit, …/history/{id}/undo
	h("GET /p/{slug}", s.personPage)
	s.refRoutes(h)
	h("GET /c/{slug}", s.characterPage)
	h("GET /studio/{slug}", s.studioPage)
	h("GET /collections/{$}", s.collectionsPage)
	h("GET /collections/new", s.collectionNewForm)
	h("POST /collections/new", s.collectionCreate)
	h("GET /collections/{id}", s.collectionPage)
	h("GET /collections/{id}/edit", s.collectionEditForm)
	h("POST /collections/{id}/edit", s.collectionSave)
	h("POST /collections/{id}/delete", s.collectionDelete)
	h("POST /collections/{id}/items", s.collectionItems)
	h("GET /forum/{$}", s.forumPage)
	h("GET /forum/{id}", s.sectionPage)
	h("POST /forum/{id}/new", s.newTopic)
	h("GET /forum/t/{id}", s.topicPage)
	h("POST /forum/t/{id}/reply", s.reply)
	h("POST /forum/t/{id}/mod", s.topicMod)
	h("POST /forum/p/{id}/mod", s.postMod)
	h("POST /follow", s.postFollow)
	h("POST /pposts", s.postPagePost)
	h("POST /pposts/{id}/like", s.likePagePost)
	h("POST /admin/pposts/{id}", s.adminPagePost)
	h("POST /quotes", s.postQuote)
	h("POST /admin/quotes/{id}", s.adminQuote)
	h("GET /feed", s.feedPage)
	h("GET /achievements", s.achievementsPage)
	h("POST /achievements/timed/{id}", s.claimTimed)
	h("POST /watch", s.watch)
	h("POST /frames", s.captureFrame)
	h("GET /frames/{file}", s.serveFrame)
	h("POST /u/{login}/award", s.crown)
	h("GET /changes.json", s.changes)
	h("GET /notifications", s.notificationsPage)
	h("GET /notifications/{id}", s.openNotification)
	h("POST /notifications/read", s.readAllNotifications)
	h("POST /account/notify", s.notifyPrefs)
	h("GET /settings/new", s.newSettingForm)
	h("POST /settings/new", s.newSetting)

	// assets
	h("GET /poster/{file}", s.poster)
	h("GET /img/{kind}/{file}", s.image)
	h("GET /media/{slug}/{path...}", s.serveMedia)
	h("GET /api/preview/{slug}", s.apiPreview)
	h("GET /api/suggest", s.apiSuggest)
	mux.Handle("GET /static/", s.staticHandler())
	h("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, s.siteView().Favicon, http.StatusFound) // it changes with the settings
	})
	h("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })

	// accounts
	h("GET /register", s.registerForm)
	h("POST /register", s.register)
	h("GET /register/sent", s.registerSent)
	h("GET /confirm", s.confirmForm)
	h("POST /confirm", s.confirm)
	h("GET /login", s.loginForm)
	h("POST /login", s.login)
	h("POST /logout", s.logout)
	h("GET /forgot", s.forgotForm)
	h("POST /forgot", s.forgot)
	h("GET /reset", s.resetForm)
	h("POST /reset", s.reset)
	h("GET /account", s.account)
	h("POST /account/password", s.changePassword)
	h("POST /account/resend", s.resendConfirm)
	h("POST /account/sessions", s.endSessions)
	h("GET /u/{login}", s.profile)

	// administration
	h("GET /admin/{$}", s.adminOverview)
	h("GET /admin/users", s.adminUsers)
	h("POST /admin/users/{id}", s.adminUserUpdate)
	h("GET /admin/moderation", s.adminModeration)
	h("POST /admin/moderation/{id}", s.adminModerate)
	h("POST /admin/revisions/{id}", s.adminRevision)
	h("POST /admin/leads/{id}", s.adminLead)
	h("GET /admin/uploads", s.adminUploads)
	h("GET /admin/timed", s.adminTimed)
	h("GET /admin/site", s.adminSite)
	h("POST /admin/site", s.adminSiteSave)
	h("GET /site/{file}", s.serveSite)
	h("GET /admin/pictures/{kind}/{slug}", s.pictures)
	h("POST /admin/pictures/{kind}/{slug}", s.picturesSave)
	h("GET /pics/{file}", s.servePics)
	h("POST /admin/timed", s.adminTimedSave)
	h("POST /admin/timed/{id}", s.adminTimedSave)
	h("POST /admin/uploads/{id}", s.adminUpload)
	h("POST /admin/refrevs/{id}", s.adminRefRev)
	h("POST /admin/reviews/{id}", s.adminReview)
	h("POST /reviews/{id}/helpful", s.reviewHelpful)

	return s.recover(s.relayed(s.logRequests(s.headers(s.withViewer(s.csrf(s.awardsAfter(mux)))))))
}

func (s *Server) staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("v") { // versioned by content hash
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		s.static.ServeHTTP(w, r)
	})
}

// ---------- middleware ----------

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; media-src 'self' blob:; "+
			"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; "+
			"script-src 'self'; frame-ancestors 'self'; form-action 'self'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

// relayed takes the client address from a relay whose signature matches proxy_secret;
// unsigned or stale relay headers are ignored (CLI_RND §3).
func (s *Server) relayed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := r.Header.Get(relay.HeaderClient)
		if ip != "" && net.ParseIP(ip) != nil && relay.Verify(s.cfg.ProxySecret, ip, r.Header.Get(relay.HeaderTime), r.Header.Get(relay.HeaderSig), time.Now()) {
			r.RemoteAddr = net.JoinHostPort(ip, "0")
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int)           { w.code = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t0 := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/poster/") {
			return
		}
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.code, "dur", time.Since(t0).Round(time.Microsecond))
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("panic", "err", v, "path", r.URL.Path, "stack", string(debug.Stack()))
				http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	return strings.Trim(host, "[]")
}
