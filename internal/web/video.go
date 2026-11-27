// video.go: uploads of video, dubs and subtitles, their moderation, the transcoding queue
// and lazy qualities (VIDEO_RND §2, §4). The worker is started by cmd/bunshinjutsu serve.
package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/media"
	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// transcoder is media.Tools; tests put a fake in its place.
type transcoder interface {
	Video(ctx context.Context, src, part string, o media.Options, progress func(float64)) (media.Plan, error)
	Fill(ctx context.Context, src, part string, heights []int, duration float64, progress func(float64)) error
	Dub(ctx context.Context, src, part, id string, m media.Meta, progress func(float64)) error
}

var (
	videoExts = []string{".mp4", ".mkv", ".webm", ".mov", ".avi", ".m4v", ".ts"}
	audioExts = []string{".m4a", ".mp3", ".aac", ".wav", ".flac", ".ogg", ".opus", ".mka"}
	subsExts  = []string{".vtt", ".srt"}
	langRe    = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{1,8})?$`)
)

func (s *Server) videoOptions() media.Options {
	c := s.cfg.Video
	return media.Options{Min: c.Min, Max: c.Max, Lazy: c.Lazy, Juice: c.Juice, Keep: c.Keep, WebM: c.WebM}
}

// partLabel: "фильм" or "1 сезон 2 серия".
func partLabel(sn, en int) string {
	if sn == 0 {
		return "фильм"
	}
	return strconv.Itoa(sn) + " сезон " + strconv.Itoa(en) + " серия"
}

func partURL(t store.Title, sn, en int) string {
	if sn == 0 {
		return titleURL(t)
	}
	return titleURL(t) + "season-" + strconv.Itoa(sn) + "/episode-" + strconv.Itoa(en)
}

func (s *Server) partDir(t store.Title, sn, en int) string {
	return filepath.Join(s.media, t.Slug, mediaPart(sn, en))
}

// ---------- the form ----------

type dubOpt struct {
	ID    int64
	Label string
}

type uploadRow struct {
	store.Upload
	Part, Href, Who, Title, Progress string
}

type uploadData struct {
	T       store.Title
	Seasons []store.Season
	Dubs    []dubOpt
	Premod  bool
	Off     string
	MaxMB   int
	Mine    []uploadRow
	Error   string
	Form    map[string]string
}

func (s *Server) dubOpts(t store.Title) []dubOpt {
	var out []dubOpt
	for _, d := range s.st.Dubs(t.ID) {
		name := d.Studio
		if st, ok := s.st.Studio(d.Studio); ok {
			name = st.Name
		}
		kind := map[string]string{"dub": "дубляж", "voiceover": "закадровая"}[d.Kind]
		out = append(out, dubOpt{d.ID, strings.TrimSpace(name + " · " + kind)})
	}
	return out
}

func (s *Server) uploadRows(list []store.Upload) []uploadRow {
	out := make([]uploadRow, 0, len(list))
	for _, u := range list {
		t, _ := s.st.TitleByID(u.TitleID)
		who, _ := s.st.UserByID(u.UserID)
		row := uploadRow{Upload: u, Part: partLabel(u.S, u.E), Href: partURL(t, u.S, u.E), Who: who.Login, Title: t.Title}
		if u.Status == store.UpWorking {
			s.progMu.Lock()
			row.Progress = strconv.Itoa(int(s.prog[u.ID]*100)) + "%"
			s.progMu.Unlock()
		}
		out = append(out, row)
	}
	return out
}

func (s *Server) uploadPage(w http.ResponseWriter, r *http.Request, t *store.Title, status int, errText string, form map[string]string) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+titleURL(*t)+"upload")
		return
	}
	if v.Perm(perm.Upload) < 1 || !v.CanView(t) {
		s.forbidden(w, r, "Выкладывать видео могут участники с подтверждённой почтой и доступом к видео этого сеттинга.")
		return
	}
	d := &uploadData{T: *t, Seasons: t.Seasons, Dubs: s.dubOpts(*t), Premod: v.Perm(perm.Upload) < 2 && !v.Staff(),
		MaxMB: s.cfg.UploadMaxMB, Error: errText, Form: form}
	if d.Form == nil {
		d.Form = map[string]string{}
	}
	if s.tc == nil {
		d.Off = "Обработка видео на этом сайте не настроена: сайт запущен с -ffmpeg bypass."
	}
	var mine []store.Upload
	for _, u := range s.st.Uploads("") {
		if u.TitleID == t.ID && (u.UserID == v.ID() || v.Staff()) {
			mine = append(mine, u)
		}
	}
	d.Mine = s.uploadRows(mine[:min(len(mine), 20)])
	s.render(w, r, status, "upload", Page{Title: "Выложить видео: " + t.Title, Crumbs: []Crumb{{t.Title, titleURL(*t)}, {Label: "Выложить видео"}}, Data: d})
}

// ---------- receiving a file ----------

// uploadPost reads the multipart body field by field and streams the file to disk.
// The CSRF field must come first: the middleware does not parse uploads (see csrf).
func (s *Server) uploadPost(w http.ResponseWriter, r *http.Request, t *store.Title) {
	v := viewerOf(r)
	if v.User == nil || v.Perm(perm.Upload) < 1 || !v.CanView(t) {
		s.forbidden(w, r, "Нет права выкладывать видео в этот сеттинг.")
		return
	}
	if s.tc == nil {
		http.Error(w, "обработка видео не настроена", http.StatusServiceUnavailable)
		return
	}
	limit := int64(s.cfg.UploadMaxMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "ожидается multipart/form-data", http.StatusBadRequest)
		return
	}
	form := map[string]string{}
	csrfOK := false
	var tmpDir, fileName string
	var size int64
	fail := func(status int, msg string) {
		if tmpDir != "" {
			os.RemoveAll(tmpDir)
		}
		if !csrfOK {
			http.Error(w, "Форма устарела: обновите страницу и отправьте ещё раз (CSRF).", http.StatusForbidden)
			return
		}
		s.uploadPage(w, r, t, status, msg, form)
	}
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			fail(http.StatusBadRequest, "Загрузка прервалась.")
			return
		}
		name := p.FormName()
		if !csrfOK {
			c, cerr := r.Cookie(csrfCookie)
			val, _ := io.ReadAll(io.LimitReader(p, 200))
			if name != csrfField || cerr != nil || subtle.ConstantTimeCompare([]byte(c.Value), val) != 1 {
				fail(http.StatusForbidden, "")
				return
			}
			csrfOK = true
			continue
		}
		if name != "file" {
			val, _ := io.ReadAll(io.LimitReader(p, 1000))
			form[name] = strings.TrimSpace(string(val))
			continue
		}
		if tmpDir != "" {
			continue // one file per upload
		}
		ext := strings.ToLower(path.Ext(p.FileName()))
		if msg := s.checkUploadForm(t, form, ext); msg != "" {
			fail(http.StatusUnprocessableEntity, msg)
			return
		}
		if err := os.MkdirAll(s.cfg.UploadDir(), 0o755); err != nil {
			fail(http.StatusInternalServerError, "Не удалось сохранить файл.")
			return
		}
		tmpDir, err = os.MkdirTemp(s.cfg.UploadDir(), ".incoming-")
		if err != nil {
			fail(http.StatusInternalServerError, "Не удалось сохранить файл.")
			return
		}
		fileName = "source" + ext
		size, err = saveTo(filepath.Join(tmpDir, fileName), p, limit)
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) || errors.Is(err, errTooBig) {
				fail(http.StatusRequestEntityTooLarge, "Файл больше "+strconv.Itoa(s.cfg.UploadMaxMB)+" МБ.")
			} else {
				fail(http.StatusBadRequest, "Загрузка прервалась.")
			}
			return
		}
	}
	if !csrfOK {
		fail(http.StatusForbidden, "")
		return
	}
	if tmpDir == "" || size == 0 {
		fail(http.StatusUnprocessableEntity, "Выберите файл.")
		return
	}
	u := store.Upload{TitleID: t.ID, UserID: v.ID(), Kind: form["kind"], File: fileName, Size: size, Status: store.UpQueued}
	u.S, u.E = formPart(form)
	switch u.Kind {
	case store.UploadDub:
		u.Dub, _ = strconv.ParseInt(form["dub"], 10, 64)
	case store.UploadSubs:
		u.Lang, u.Label, u.Forced = form["lang"], clip(form["label"], 60), form["forced"] == "1"
	}
	if v.Perm(perm.Upload) < 2 && !v.Staff() {
		u.Status = store.UpPending
	}
	u, err = s.st.AddUpload(u)
	if err != nil {
		fail(http.StatusUnprocessableEntity, "Такой озвучки у сеттинга нет.")
		return
	}
	if err := os.Rename(tmpDir, filepath.Join(s.cfg.UploadDir(), strconv.FormatInt(u.ID, 10))); err != nil {
		os.RemoveAll(tmpDir)
		s.st.UpdateUpload(u.ID, func(x *store.Upload) error {
			x.Status, x.Error = store.UpFailed, "файл не сохранён"
			return nil
		})
		http.Error(w, "internal error", 500)
		return
	}
	if u.Status == store.UpQueued {
		s.wakeWorker()
		redirect(w, r, withMsg(titleURL(*t)+"upload", "upload-queued"))
		return
	}
	redirect(w, r, withMsg(titleURL(*t)+"upload", "upload-pending"))
}

var errTooBig = errors.New("too big")

func saveTo(dst string, src io.Reader, limit int64) (int64, error) {
	f, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(src, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = errTooBig
	}
	return n, err
}

// formPart reads "part": "film" or "s<season>e<episode>".
func formPart(form map[string]string) (int, int) {
	p := form["part"]
	if p == "" || p == "film" {
		return 0, 0
	}
	sv, ev, ok := strings.Cut(strings.TrimPrefix(p, "s"), "e")
	if !ok {
		return -1, -1
	}
	sn, e1 := strconv.Atoi(sv)
	en, e2 := strconv.Atoi(ev)
	if e1 != nil || e2 != nil {
		return -1, -1
	}
	return sn, en
}

// checkUploadForm validates the fields before the file is written.
func (s *Server) checkUploadForm(t *store.Title, form map[string]string, ext string) string {
	sn, en := formPart(form)
	if len(t.Seasons) == 0 {
		if sn != 0 {
			return "У фильма нет серий."
		}
	} else if se := t.Season(sn); se == nil || en < 1 || en > se.Episodes {
		return "Выберите сезон и серию."
	}
	switch form["kind"] {
	case store.UploadVideo:
		if !slices.Contains(videoExts, ext) {
			return "Видео — файл " + strings.Join(videoExts, ", ") + "."
		}
	case store.UploadDub:
		if !slices.Contains(audioExts, ext) && !slices.Contains(videoExts, ext) {
			return "Озвучка — звуковой файл " + strings.Join(audioExts, ", ") + " или видео со звуком."
		}
		id, _ := strconv.ParseInt(form["dub"], 10, 64)
		if !slices.ContainsFunc(s.st.Dubs(t.ID), func(d store.Dub) bool { return d.ID == id }) {
			return "Выберите озвучку из списка сеттинга."
		}
	case store.UploadSubs:
		if !slices.Contains(subsExts, ext) {
			return "Субтитры — файл .vtt или .srt."
		}
		if !langRe.MatchString(form["lang"]) {
			return "Язык субтитров — код вроде ru, en, ru-forced."
		}
	default:
		return "Выберите, что загружаете."
	}
	return ""
}

// ---------- the worker ----------

// VideoOn reports whether ffmpeg is configured and uploads are accepted.
func (s *Server) VideoOn() bool { return s.tc != nil }

func (s *Server) wakeWorker() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// RunWorker processes queued uploads one at a time until ctx ends. An upload cut off by a
// restart is queued again (VIDEO_RND §2).
func (s *Server) RunWorker(ctx context.Context) {
	if s.tc == nil {
		return
	}
	for _, u := range s.st.Uploads(store.UpWorking) {
		s.st.UpdateUpload(u.ID, func(x *store.Upload) error { x.Status = store.UpQueued; return nil })
	}
	for {
		u, ok := s.st.NextQueued()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				continue
			case <-time.After(time.Minute):
				continue
			}
		}
		s.process(ctx, u)
		if ctx.Err() != nil {
			return
		}
	}
}

func (s *Server) process(ctx context.Context, u store.Upload) {
	t, ok := s.st.TitleByID(u.TitleID)
	if !ok {
		s.finish(u, store.UpFailed, "сеттинг удалён", nil)
		return
	}
	s.st.UpdateUpload(u.ID, func(x *store.Upload) error { x.Status, x.Error = store.UpWorking, ""; return nil })
	progress := func(f float64) {
		s.progMu.Lock()
		s.prog[u.ID] = f
		s.progMu.Unlock()
	}
	defer func() {
		s.progMu.Lock()
		delete(s.prog, u.ID)
		s.progMu.Unlock()
	}()
	src := filepath.Join(s.cfg.UploadDir(), strconv.FormatInt(u.ID, 10), u.File)
	part := s.partDir(t, u.S, u.E)
	slog.Info("transcoding", "upload", u.ID, "kind", u.Kind, "title", t.Slug, "part", mediaPart(u.S, u.E))
	t0 := time.Now()
	var err error
	var deferred []int
	switch {
	case u.Kind == store.UploadVideo && len(u.Pending) > 0:
		err = s.tc.Fill(ctx, src, part, u.Pending, 0, progress)
	case u.Kind == store.UploadVideo:
		var p media.Plan
		p, err = s.tc.Video(ctx, src, part, s.videoOptions(), progress)
		deferred = p.Deferred
	case u.Kind == store.UploadDub:
		name := "Озвучка"
		for _, d := range s.dubOpts(t) {
			if d.ID == u.Dub {
				name = d.Label
			}
		}
		err = s.tc.Dub(ctx, src, part, "dub-"+strconv.FormatInt(u.Dub, 10), media.Meta{Name: name, Lang: "ru"}, progress)
	case u.Kind == store.UploadSubs:
		err = media.Subs(src, part, u.Lang, media.Meta{Name: cmpOr(u.Label, u.Lang), Lang: strings.SplitN(u.Lang, "-", 2)[0], Forced: u.Forced || strings.HasSuffix(u.Lang, "-forced"), Default: u.Lang == "ru"})
	}
	if ctx.Err() != nil {
		return // stopped: the restart queues it again
	}
	slog.Info("transcoded", "upload", u.ID, "err", err, "dur", time.Since(t0).Round(time.Millisecond))
	switch {
	case err != nil:
		s.finish(u, store.UpFailed, clip(err.Error(), 500), nil)
	case len(deferred) > 0:
		s.finish(u, store.UpLazy, "", deferred)
	default:
		s.finish(u, store.UpDone, "", nil)
	}
}

// finish records the result; the source goes once nothing is left to make from it.
func (s *Server) finish(u store.Upload, status, errText string, pending []int) {
	if status == store.UpDone { // before the status: "done" means nothing is left on disk
		os.RemoveAll(filepath.Join(s.cfg.UploadDir(), strconv.FormatInt(u.ID, 10)))
	}
	s.st.UpdateUpload(u.ID, func(x *store.Upload) error {
		x.Status, x.Error, x.Pending = status, errText, pending
		return nil
	})
	if status == store.UpLazy {
		return
	}
	t, _ := s.st.TitleByID(u.TitleID)
	what := map[string]string{store.UploadVideo: "Видео", store.UploadDub: "Озвучка", store.UploadSubs: "Субтитры"}[u.Kind]
	text := what + " «" + t.Title + "», " + partLabel(u.S, u.E) + ": готово"
	if status == store.UpFailed {
		text = what + " «" + t.Title + "», " + partLabel(u.S, u.E) + ": ошибка обработки — " + clip(errText, 120)
	}
	s.notify(0, u.UserID, store.NotifModeration, text, partURL(t, u.S, u.E))
	s.checkAwards(u.UserID)
}

// lazyFill queues the deferred qualities of a part on the first view of its master playlist.
func (s *Server) lazyFill(t store.Title, part string) {
	for _, u := range s.st.Uploads(store.UpLazy) {
		if u.TitleID == t.ID && mediaPart(u.S, u.E) == part {
			s.st.UpdateUpload(u.ID, func(x *store.Upload) error {
				if x.Status != store.UpLazy {
					return errors.New("changed")
				}
				x.Status = store.UpQueued
				return nil
			})
			s.wakeWorker()
		}
	}
}

// ---------- moderation ----------

func (s *Server) adminUploads(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	list := s.st.Uploads("")
	d := &adminData{Uploads: s.uploadRows(list[:min(len(list), 100)])}
	d.Counts = map[string]int{"queued": len(s.st.Uploads(store.UpQueued)), "failed": len(s.st.Uploads(store.UpFailed))}
	if s.tc == nil {
		d.Error = "Обработка видео не настроена: serve запущен с -ffmpeg bypass."
	}
	s.adminPage(w, r, v, "uploads", "Загрузки", d)
}

// adminUpload: approve or reject a pending upload, retry a failed one.
func (s *Server) adminUpload(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	act, note := r.PostFormValue("action"), clip(strings.TrimSpace(r.PostFormValue("note")), 200)
	var from, to string
	switch act {
	case "approve":
		from, to = store.UpPending, store.UpQueued
	case "reject":
		from, to = store.UpPending, store.UpRejected
	case "retry":
		from, to = store.UpFailed, store.UpQueued
	default:
		http.Error(w, "bad action", http.StatusBadRequest)
		return
	}
	u, err := s.st.UpdateUpload(id, func(x *store.Upload) error {
		if x.Status != from {
			return store.ErrConflict
		}
		x.Status, x.Error, x.ModBy, x.ModNote = to, "", v.ID(), note
		return nil
	})
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Загрузка уже в другом состоянии.", http.StatusConflict)
		return
	}
	if act != "retry" {
		t, _ := s.st.TitleByID(u.TitleID)
		s.notifyDecision(v.ID(), u.UserID, act == "approve", "Загрузка «"+t.Title+"», "+partLabel(u.S, u.E), note, partURL(t, u.S, u.E))
	}
	if to == store.UpRejected {
		os.RemoveAll(filepath.Join(s.cfg.UploadDir(), strconv.FormatInt(u.ID, 10)))
	}
	if to == store.UpQueued {
		s.wakeWorker()
	}
	back := "/admin/uploads"
	if r.PostFormValue("back") == "moderation" {
		back = "/admin/moderation"
	}
	redirect(w, r, withMsg(back, "saved"))
}
