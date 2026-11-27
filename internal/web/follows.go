// Follows: POST /follow toggles a follow; followInfo feeds the button on profile,
// person, studio, collection and setting pages (FEED_RND §2).
package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bunshinjutsu/internal/store"
)

type followInfo struct {
	Target string
	Label  string // "Подписаться" or "Отслеживать" (titles)
	On     bool
	Can    bool // signed in and not oneself
	Guest  bool
	Count  int
	Back   string
	CSRF   string
}

// followTarget checks that a target exists and the viewer may see it; it returns its page.
func (s *Server) followTarget(v *Viewer, target string) (string, bool) {
	kind, key, ok := strings.Cut(target, ":")
	if !ok || key == "" {
		return "", false
	}
	id, _ := strconv.ParseInt(key, 10, 64)
	switch kind {
	case "u":
		u, ok := s.st.UserByID(id)
		return "/u/" + u.Login, ok && strconv.FormatInt(id, 10) == key
	case "p":
		_, ok := s.st.Person(key)
		return "/p/" + key, ok
	case "s":
		_, ok := s.st.Studio(key)
		return "/studio/" + key, ok
	case "c":
		c, ok := s.st.CollectionByID(id)
		return "/collections/" + key, ok && c.Public && strconv.FormatInt(id, 10) == key
	case "t":
		t, ok := s.st.TitleByID(id)
		return titleURL(t), ok && v.Sees(&t) && strconv.FormatInt(id, 10) == key
	}
	return "", false
}

func (s *Server) follow(v *Viewer, target, back string) followInfo {
	f := followInfo{Target: target, Label: "Подписаться", Count: len(s.st.Followers(target)), Back: back, CSRF: v.CSRF, Guest: v.User == nil}
	if strings.HasPrefix(target, "t:") {
		f.Label = "Отслеживать"
	}
	if v.User != nil && target != "u:"+strconv.FormatInt(v.ID(), 10) {
		f.Can = true
		f.On = s.st.Follows(v.ID(), target)
	}
	return f
}

// postFollow handles POST /follow: target=…, back=….
func (s *Server) postFollow(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login")
		return
	}
	target := r.PostFormValue("target")
	page, ok := s.followTarget(v, target)
	if !ok {
		http.Error(w, "unknown target", http.StatusBadRequest)
		return
	}
	if target == "u:"+strconv.FormatInt(v.ID(), 10) {
		http.Error(w, "Подписаться на себя нельзя.", http.StatusConflict)
		return
	}
	on, err := s.st.ToggleFollow(v.ID(), target)
	if errors.Is(err, store.ErrTooMany) {
		http.Error(w, "У вас уже "+strconv.Itoa(store.MaxFollows)+" подписок — это предел.", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	if on {
		s.onFollow(v, target)
	}
	m := "unfollowed"
	if on {
		m = "followed"
	}
	redirect(w, r, withMsg(safeBack(r.PostFormValue("back"), page), m))
}

// onFollow is the hook for "someone followed you" (notifications, step 3).
func (s *Server) onFollow(v *Viewer, target string) {}
