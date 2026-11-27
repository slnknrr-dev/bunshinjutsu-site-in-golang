// frames.go: frames captured in the browser from the player for posts and quotes —
// checked, re-encoded and served with access checks (PERSONA_RND §9).
package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // a browser may send PNG
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

const (
	maxFrameBytes = 2 << 20
	maxFrameSide  = 4096
)

func (s *Server) framesDir() string { return filepath.Join(s.cfg.Root, "frames") }

func frameSrc(id int64) string { return "/frames/" + strconv.FormatInt(id, 10) + ".jpg" }

type frameOpt struct {
	ID         int64
	Src, Label string
}

// frameOpts are a member's latest frames for the post and quote forms.
func (s *Server) frameOpts(v *Viewer) []frameOpt {
	if v.User == nil {
		return nil
	}
	var out []frameOpt
	for _, f := range s.st.RecentFrames(v.ID(), 6) {
		m := store.Moment{TitleID: f.TitleID, S: f.S, E: f.E, T: f.T}
		if mv := s.momentView(v, &m); mv != nil {
			out = append(out, frameOpt{f.ID, frameSrc(f.ID), mv.Label})
		}
	}
	return out
}

// captureFrame: POST /frames {title, s, e, t, file} from the player's 📸.
func (s *Server) captureFrame(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil || v.Perm(perm.Contribute) < 1 {
		http.Error(w, "Захватывать моменты могут участники, которые пишут посты.", http.StatusForbidden)
		return
	}
	t, sn, en, ok := s.partOf(r, v)
	sec, err := strconv.Atoi(r.PostFormValue("t"))
	if !ok || err != nil || sec < 0 || sec > 24*3600 {
		http.Error(w, "bad moment", http.StatusBadRequest)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "no picture", http.StatusBadRequest)
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxFrameBytes+1))
	if err != nil || len(raw) > maxFrameBytes {
		http.Error(w, "the picture is over 2 MB", http.StatusRequestEntityTooLarge)
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxFrameSide || cfg.Height > maxFrameSide {
		http.Error(w, "not a JPEG or PNG frame", http.StatusBadRequest)
		return
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		http.Error(w, "not a JPEG or PNG frame", http.StatusBadRequest)
		return
	}
	if !s.postLimit.Allow("f" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	var out bytes.Buffer // re-encoded: only pixels reach the disk
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	f, err := s.st.AddFrame(store.Frame{TitleID: t.ID, S: sn, E: en, T: sec, UserID: v.ID()})
	if errors.Is(err, store.ErrTooMany) {
		http.Error(w, "Слишком много захваченных моментов.", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	if err := os.MkdirAll(s.framesDir(), 0o755); err == nil {
		err = os.WriteFile(filepath.Join(s.framesDir(), strconv.FormatInt(f.ID, 10)+".jpg"), out.Bytes(), 0o644)
	}
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	m := store.Moment{TitleID: t.ID, S: sn, E: en, T: sec}
	label := s.momentView(v, &m).Label
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": f.ID, "src": frameSrc(f.ID), "label": label})
}

// serveFrame: GET /frames/{id}.jpg — the author and staff always; others once a published post
// or quote shows it, and only with access to the title's video.
func (s *Server) serveFrame(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("file"), ".jpg")
	id, err := strconv.ParseInt(name, 10, 64)
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	f, ok := s.st.FrameByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := viewerOf(r)
	t, ok := s.st.TitleByID(f.TitleID)
	if !ok || !v.Sees(&t) || !v.CanView(&t) {
		http.NotFound(w, r)
		return
	}
	mine := v.User != nil && (f.UserID == v.ID() || v.Staff())
	used := s.st.FrameUsed(id)
	if !mine && !used {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filepath.Join(s.framesDir(), name+".jpg"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	st, _ := file.Stat()
	w.Header().Set("Content-Type", "image/jpeg")
	if used && t.Access == 0 && !t.Draft {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=600")
	}
	http.ServeContent(w, r, "", st.ModTime(), file)
}
