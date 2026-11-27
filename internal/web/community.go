// Community: votes, reviews, collections and the forum (COMMUNITY_RND).
// Routes are registered in server.go; title-bound ones come through titlePost.
package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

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
	m := "voted"
	if err := s.st.SetVote(cur); errors.Is(err, store.ErrScoreInReview) {
		m = "score-kept"
	} else if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, withMsg(safeBack(r.PostFormValue("back"), titleURL(*t))+"#rate", m))
}

// ---------- reviews (COMMUNITY_RND §3) ----------

const (
	minCritique = 1500 // runes
	maxReview   = 20000
)

type reviewView struct {
	store.Review
	Login   string
	Helpful int
	Marked  bool // the viewer marked it useful
	Own     bool
	Class   string // score colour: shi / smid / slo
}

type reviewsData struct {
	T           *store.Title
	Items       []reviewView
	Perm        int // review: 0 none, 1 reviews, 2 + critiques
	CanView     bool
	Mine        *store.Review
	Staff       bool
	MinCritique int
	Scores      []int
	Error       string        // a refused form
	Draft       *store.Review // the text to show in the form: the posted one, else the own review
}

func scoreClass(n int) string {
	switch {
	case n >= 8:
		return "shi"
	case n >= 6:
		return "smid"
	}
	return "slo"
}

func (s *Server) reviewView(v *Viewer, x store.Review) reviewView {
	u, _ := s.st.UserByID(x.UserID)
	rv := reviewView{Review: x, Login: u.Login, Helpful: len(x.Helpful), Own: v.User != nil && x.UserID == v.ID(), Class: scoreClass(x.Score)}
	rv.Marked = v.User != nil && slices.Contains(x.Helpful, v.ID())
	return rv
}

func (s *Server) reviews(v *Viewer, t *store.Title) *reviewsData {
	d := &reviewsData{T: t, Perm: v.Perm(perm.Review), CanView: v.CanView(t), Staff: v.Staff(), MinCritique: minCritique, Scores: []int{10, 9, 8, 7, 6, 5, 4, 3, 2, 1}}
	for _, x := range s.st.Reviews(t.ID, v.ID(), v.Staff()) {
		d.Items = append(d.Items, s.reviewView(v, x))
	}
	if v.User != nil {
		if mine, ok := s.st.ReviewOf(v.ID(), t.ID); ok {
			d.Mine, d.Draft = &mine, &mine
		}
	}
	return d
}

// postReview handles POST {title}/review: writes or rewrites the member's review.
func (s *Server) postReview(w http.ResponseWriter, r *http.Request, t *store.Title) {
	v := viewerOf(r)
	lvl := v.Perm(perm.Review)
	if v.User == nil || lvl == 0 {
		s.forbidden(w, r, "Отзывы могут оставлять зарегистрированные пользователи.")
		return
	}
	if !v.CanView(t) {
		s.forbidden(w, r, "Нужен уровень допуска "+strconv.Itoa(t.Access)+".")
		return
	}
	kind := r.PostFormValue("kind")
	if kind != store.CritiqueKind {
		kind = store.ReviewKind
	}
	if kind == store.CritiqueKind && lvl < 2 {
		s.forbidden(w, r, "Рецензии пишут пользователи с подтверждённой почтой.")
		return
	}
	score, _ := strconv.Atoi(r.PostFormValue("score"))
	text := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))
	n := utf8.RuneCountInString(text)
	var errs []string
	if score < 1 || score > 10 {
		errs = append(errs, "Поставьте оценку от 1 до 10.")
	}
	if n == 0 || !utf8.ValidString(text) {
		errs = append(errs, "Напишите текст отзыва.")
	} else if n > maxReview {
		errs = append(errs, "Слишком длинный текст: до "+strconv.Itoa(maxReview)+" знаков.")
	} else if kind == store.CritiqueKind && n < minCritique {
		errs = append(errs, "Рецензия — от "+strconv.Itoa(minCritique)+" знаков, сейчас "+strconv.Itoa(n)+". Короткий текст можно опубликовать как отзыв.")
	}
	if len(errs) > 0 {
		s.settingPageWith(w, r, t, http.StatusUnprocessableEntity, func(d *settingData) {
			d.Reviews.Error = strings.Join(errs, " ")
			d.Reviews.Draft = &store.Review{Kind: kind, Score: score, Text: text}
		})
		return
	}
	if !s.postLimit.Allow("c" + strconv.FormatInt(v.ID(), 10)) {
		http.Error(w, "Слишком часто. Подождите минуту.", http.StatusTooManyRequests)
		return
	}
	// critiques always go through premoderation; reviews only while the e-mail is unconfirmed
	status := store.ReviewPublished
	if kind == store.CritiqueKind || v.Perm(perm.Comment) < 2 {
		status = store.ReviewPending
	}
	if _, err := s.st.SaveReview(store.Review{TitleID: t.ID, UserID: v.ID(), Kind: kind, Score: score, Text: text, Status: status}); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	m := "review-posted"
	if status == store.ReviewPending {
		m = "review-pending"
	}
	redirect(w, r, withMsg(titleURL(*t)+"#reviews", m))
}

// reviewHelpful handles POST /reviews/{id}/helpful.
func (s *Server) reviewHelpful(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil || v.Perm(perm.Review) < 1 {
		s.forbidden(w, r, "Отмечать отзывы могут зарегистрированные пользователи.")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	x, ok := s.st.ReviewByID(id)
	t, tok := s.st.TitleByID(x.TitleID)
	if !ok || !tok || !v.Sees(&t) {
		s.notFound(w, r)
		return
	}
	if _, err := s.st.ToggleHelpful(id, v.ID()); errors.Is(err, store.ErrConflict) {
		http.Error(w, "Свой отзыв отметить нельзя.", http.StatusConflict)
		return
	} else if err != nil {
		s.notFound(w, r)
		return
	}
	redirect(w, r, titleURL(t)+"#rv"+strconv.FormatInt(id, 10))
}

// adminReview handles POST /admin/reviews/{id}: approve, reject or hide.
func (s *Server) adminReview(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status := map[string]string{"approve": store.ReviewPublished, "reject": store.ReviewRejected, "hide": store.ReviewHidden}[r.PostFormValue("action")]
	if status == "" {
		http.Error(w, "bad action", http.StatusBadRequest)
		return
	}
	x, err := s.st.SetReviewStatus(id, status, v.ID(), strings.TrimSpace(r.PostFormValue("note")))
	if err != nil {
		s.notFound(w, r)
		return
	}
	if t, ok := s.st.TitleByID(x.TitleID); ok && status != store.ReviewHidden {
		what := "Ваш отзыв на «" + t.Title + "»"
		if x.Kind == store.CritiqueKind {
			what = "Ваша рецензия на «" + t.Title + "»"
		}
		s.notifyDecision(v.ID(), x.UserID, status == store.ReviewPublished, what, x.ModNote, titleURL(t)+"#rv"+strconv.FormatInt(x.ID, 10))
	}
	if back := r.PostFormValue("back"); back != "" {
		t, _ := s.st.TitleByID(x.TitleID)
		redirect(w, r, withMsg(titleURL(t)+"#reviews", "saved"))
		return
	}
	redirect(w, r, "/admin/moderation?m=saved")
}

type modReview struct {
	View        reviewView
	Title, Href string
}

func (s *Server) pendingReviews(v *Viewer) []modReview {
	var out []modReview
	for _, x := range s.st.PendingReviews() {
		t, _ := s.st.TitleByID(x.TitleID)
		out = append(out, modReview{View: s.reviewView(v, x), Title: t.Title, Href: titleURL(t)})
	}
	return out
}
