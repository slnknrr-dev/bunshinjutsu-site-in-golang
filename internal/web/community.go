// Community: votes, reviews, collections and the forum (COMMUNITY_RND).
// Routes are registered in server.go; title-bound ones come through titlePost.
package web

import (
	"net/http"
	"strconv"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// voteInfo feeds the stars and 👍 / 👎 on a setting page.
type voteInfo struct {
	Can   bool // review >= 1 and the title is viewable
	Mine  store.Vote
	Stars []bool
	Live  int    // scores given on the site
	Back  string // the page to return to
}

func (s *Server) voteInfo(v *Viewer, t *store.Title) voteInfo {
	vi := voteInfo{Can: v.User != nil && v.Perm(perm.Review) >= 1 && v.CanView(t), Live: s.st.LiveVotes(t.ID), Back: titleURL(*t)}
	if v.User != nil {
		vi.Mine, _ = s.st.VoteOf(v.ID(), t.ID)
	}
	for i := 0; i < 10; i++ {
		if vi.Mine.Score > 0 {
			vi.Stars = append(vi.Stars, i < vi.Mine.Score)
		} else {
			vi.Stars = append(vi.Stars, float64(i) < t.Ratings.Site-0.5)
		}
	}
	return vi
}

// vote handles POST {title}/vote: score=1..10 or like=1|-1; the same value again takes it back.
func (s *Server) vote(w http.ResponseWriter, r *http.Request, t *store.Title) {
	v := viewerOf(r)
	if v.User == nil || v.Perm(perm.Review) < 1 {
		s.forbidden(w, r, "Оценивать могут зарегистрированные пользователи.")
		return
	}
	if !v.CanView(t) {
		s.forbidden(w, r, "Нужен уровень допуска "+strconv.Itoa(t.Access)+".")
		return
	}
	cur, _ := s.st.VoteOf(v.ID(), t.ID)
	cur.UserID, cur.TitleID, cur.At = v.ID(), t.ID, s.st.Now().UTC()
	if x := r.PostFormValue("score"); x != "" {
		n, err := strconv.Atoi(x)
		if err != nil || n < 1 || n > 10 {
			http.Error(w, "bad score", http.StatusBadRequest)
			return
		}
		if n == cur.Score {
			n = 0
		}
		cur.Score = n
	} else if x := r.PostFormValue("like"); x == "1" || x == "-1" {
		n, _ := strconv.Atoi(x)
		if n == cur.Like {
			n = 0
		}
		cur.Like = n
	} else {
		http.Error(w, "nothing to vote", http.StatusBadRequest)
		return
	}
	if err := s.st.SetVote(cur); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, withMsg(safeBack(r.PostFormValue("back"), titleURL(*t))+"#rate", "voted"))
}
