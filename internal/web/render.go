package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// Page is what every template receives.
type Page struct {
	V      *Viewer
	Title  string
	Active string // nav item id
	Crumbs []Crumb
	Wide   bool
	Q      url.Values
	Flash  string
	Error  string
	Data   any

	// link preview (SITE_RND §6); render fills S, URL and the defaults
	Desc   string
	OGType string
	Image  string // a page picture for og:image, else the site one
	URL    string
	S      siteView
}

type Crumb struct{ Label, Href string }

type templates struct {
	pages map[string]*template.Template
}

var kindLabel = map[store.Kind]string{
	store.KindSerial: "Сериал", store.KindMovie: "Фильм", store.KindAnime: "Аниме",
	store.KindDorama: "Дорама", store.KindCartoon: "Мультсериал",
}
var kindPlural = map[store.Kind]string{
	store.KindSerial: "Сериалы", store.KindMovie: "Фильмы", store.KindAnime: "Аниме",
	store.KindDorama: "Дорамы", store.KindCartoon: "Мультсериалы",
}
var statusLabel = map[string]string{"ongoing": "Выходит", "finished": "Завершён", "announced": "Анонс"}

// Plural picks the Russian plural form for n.
func Plural(n int, one, few, many string) string {
	m10, m100 := n%10, n%100
	switch {
	case m10 == 1 && m100 != 11:
		return one
	case m10 >= 2 && m10 <= 4 && (m100 < 10 || m100 >= 20):
		return few
	}
	return many
}

func titleURL(t store.Title) string { return "/" + string(t.Kind) + "/" + t.Slug + "/" }

func userHue(name string) int {
	h := 0
	for _, r := range name {
		h = (h*31 + int(r)) % 360
	}
	return h
}

var funcs = template.FuncMap{
	"plural":     Plural,
	"kindLabel":  func(k store.Kind) string { return kindLabel[k] },
	"kindPlural": func(k store.Kind) string { return kindPlural[k] },
	"status":     func(s string) string { return statusLabel[s] },
	"titleURL":   titleURL,
	"rate":       func(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) },
	"add":        func(a, b int) int { return a + b },
	"seq": func(from, to int) []int {
		var out []int
		for i := from; i <= to; i++ {
			out = append(out, i)
		}
		return out
	},
	"pct": func(a, b int) int {
		if b == 0 {
			return 0
		}
		return a * 100 / b
	},
	"join":  strings.Join,
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
	"hue":   userHue,
	"initial": func(s string) string {
		r := []rune(s)
		if len(r) == 0 {
			return "?"
		}
		return strings.ToUpper(string(r[0]))
	},
	"date": func(t time.Time) string { return t.Local().Format("02.01.2006 15:04") },
	"mb": func(n int64) string {
		if n < 1<<20 {
			return strconv.FormatInt((n+1023)>>10, 10) + " КБ"
		}
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " МБ"
	},
	"day":         func(t time.Time) string { return t.Local().Format("02.01.2006") },
	"roleLabel":   func(r string) string { return perm.Info(perm.Role(r)).Label },
	"isStaffRole": func(r string) bool { return perm.Role(r).Staff() },
	// qset returns "?<query>" with key set to val (page reset unless key is page).
	"qset": func(q url.Values, key, val string) string {
		n := url.Values{}
		for k, v := range q {
			n[k] = append([]string(nil), v...)
		}
		n.Set(key, val)
		if key != "page" {
			n.Del("page")
		}
		return "?" + n.Encode()
	},
	"has": func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	},
	"qget":       func(q url.Values, k string) string { return q.Get(k) },
	"personRole": roleText,
	"qall":       func(q url.Values, k string) []string { return q[k] },
	"genres":     func() []string { return Genres },
	"countries":  func() []string { return Countries },
	"years": func() []int {
		var ys []int
		for y := yearMax; y > yearMax-12; y-- {
			ys = append(ys, y)
		}
		return ys
	},
	"sortOpts": func() [][3]string {
		return [][3]string{{"added", "По дате добавления", "Новые"}, {"rating", "По рейтингу", "По рейтингу"}, {"year", "По году", "По году"}, {"title", "По алфавиту", "А–Я"}}
	},
	"list": func(v ...any) []any { return v },
	"revStatus": func(s string) string {
		return map[string]string{"pending": "на проверке", "applied": "принята", "rejected": "отклонена"}[s]
	},
	"revClass": func(s string) string {
		return map[string]string{"pending": "warn", "applied": "ok", "rejected": "danger"}[s]
	},
	"revKind": func(k string) string {
		return map[string]string{"create": "создание", "undo": "откат", "edit": "правка"}[k]
	},
	"pairs": func(xs []string) [][2]string {
		out := make([][2]string, len(xs))
		for i, x := range xs {
			out[i] = [2]string{x, x}
		}
		return out
	},
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
}

// assetVersion hashes every static file, so /static/x.css?v=<hash> can be cached
// forever and still change on every deploy.
func assetVersion(fsys fs.FS) string {
	h := sha256.New()
	fs.WalkDir(fsys, "static", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(fsys, p)
			h.Write([]byte(p))
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:10]
}

// loadTemplates parses every page with the layout; extra are the server's own functions (icons).
func loadTemplates(fsys fs.FS, extra template.FuncMap) (*templates, error) {
	ver := assetVersion(fsys)
	base, err := template.New("").Funcs(funcs).Funcs(template.FuncMap{
		"asset": func(p string) string { return "/static/" + p + "?v=" + ver },
	}).Funcs(extra).ParseFS(fsys, "templates/layout.html", "templates/partials.html")
	if err != nil {
		return nil, err
	}
	files, err := fs.Glob(fsys, "templates/*.html")
	if err != nil {
		return nil, err
	}
	t := &templates{pages: map[string]*template.Template{}}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".html")
		if name == "layout" || name == "partials" {
			continue
		}
		c, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := c.ParseFS(fsys, f); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		t.pages[name] = c
	}
	return t, nil
}

// render executes a page template into a buffer first, so a template error
// never produces a half-written 200 response.
func (s *Server) render(w http.ResponseWriter, r *http.Request, code int, name string, p Page) {
	t, ok := s.tpl.pages[name]
	if !ok {
		panic("unknown template " + name)
	}
	p.V = viewerOf(r)
	if p.Q == nil {
		p.Q = r.URL.Query()
	}
	if p.Flash == "" {
		p.Flash = flashText[r.URL.Query().Get("m")]
	}
	p.S, p.URL = s.siteView(), s.cfg.BaseURL+r.URL.Path
	p.Desc = pageDesc(cmpOr(p.Desc, p.S.Desc))
	p.OGType = cmpOr(p.OGType, "website")
	if p.Image != "" {
		p.S.OGImage = s.cfg.BaseURL + p.Image
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", p); err != nil {
		slog.Error("template", "name", name, "err", err)
		http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	buf.WriteTo(w)
}

// Flash messages are passed as short codes (?m=…) so no user text is reflected.
var flashText = map[string]string{
	"pw":             "Пароль изменён. Остальные сеансы завершены.",
	"resent":         "Письмо отправлено ещё раз.",
	"sessions":       "Остальные сеансы завершены.",
	"reset":          "Пароль обновлён — войдите с новым паролем.",
	"confirmed":      "Почта подтверждена. Добро пожаловать!",
	"pending":        "Комментарий отправлен на премодерацию.",
	"posted":         "Комментарий опубликован.",
	"saved":          "Сохранено.",
	"login":          "Вы вошли.",
	"bye":            "Вы вышли из аккаунта.",
	"edited":         "Правка сохранена.",
	"voted":          "Голос учтён.",
	"quote-posted":   "Цитата добавлена.",
	"quote-pending":  "Цитата отправлена на модерацию — она появится после проверки.",
	"ppost-posted":   "Пост опубликован.",
	"ppost-pending":  "Пост отправлен на модерацию — он появится после проверки.",
	"read":           "Все уведомления прочитаны.",
	"followed":       "Вы подписались — новое появится в ленте.",
	"unfollowed":     "Подписка отменена.",
	"topic-created":  "Тема создана.",
	"replied":        "Ответ опубликован.",
	"coll-created":   "Подборка создана.",
	"coll-deleted":   "Подборка удалена.",
	"coll-added":     "Добавлено в подборку.",
	"coll-removed":   "Убрано из подборки.",
	"score-kept":     "Оценка входит в ваш отзыв: её можно изменить, но не снять.",
	"review-posted":  "Отзыв опубликован.",
	"review-pending": "Отзыв отправлен на модерацию — он появится после проверки.",
	"suggested":      "Правка отправлена на премодерацию — она появится после проверки.",
	"undone":         "Правка откачена.",
	"lead-applied":   "Заявка на ведение отправлена — её рассмотрят сотрудники.",
	"lead-left":      "Вы больше не ведёте этот сеттинг.",
	"lead-withdrawn": "Заявка на ведение отозвана.",
	"created":        "Сеттинг создан.",
	"upload-queued":  "Файл загружен и поставлен в очередь обработки — следите за статусом ниже.",
	"upload-pending": "Файл загружен и ждёт проверки сотрудником.",
	"draft":          "Черновик создан и отправлен на проверку. Пока его видите только вы и сотрудники.",
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, "error", Page{Title: "Не найдено", Data: errData{Icon: "∅", Head: "Страница не найдена", Text: "Возможно, её переименовали или удалили."}})
}

func (s *Server) forbidden(w http.ResponseWriter, r *http.Request, why string) {
	s.render(w, r, http.StatusForbidden, "error", Page{Title: "Нет доступа", Data: errData{Icon: "🔒", Head: "Нет доступа", Text: why, Role: true}})
}

type errData struct {
	Icon, Head, Text string
	Role             bool
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// safeBack accepts only local paths as a redirect target.
func safeBack(p, def string) string {
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") {
		return def
	}
	return p
}
