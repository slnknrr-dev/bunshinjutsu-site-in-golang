// Votes: a member's score (1–10) and like (👍 / 👎) for a title, and the site
// rating built from them on top of the seed rating (COMMUNITY_RND §2).
package store

import (
	"errors"
	"strconv"
	"time"
)

const opVote = "vote"

var ErrBadVote = errors.New("store: score must be 0..10 and like -1..1")

// ErrScoreInReview: a member with a review cannot take the score back, only change it.
var ErrScoreInReview = errors.New("store: the score belongs to a review")

// Vote is one member's opinion of a title; one record per pair, overwritten.
// Score 0 and Like 0 mean "not given".
type Vote struct {
	UserID  int64     `json:"user_id"`
	TitleID int64     `json:"title_id"`
	Score   int       `json:"score,omitempty"`
	Like    int       `json:"like,omitempty"`
	At      time.Time `json:"at"`
}

func voteKey(uid, tid int64) string {
	return strconv.FormatInt(uid, 10) + ":" + strconv.FormatInt(tid, 10)
}

// voteAgg is derived in apply, never stored: snapshot and journal cannot disagree.
type voteAgg struct{ sum, n, up, down int }

func (a *voteAgg) add(v *Vote, sign int) {
	if v.Score > 0 {
		a.sum += sign * v.Score
		a.n += sign
	}
	switch v.Like {
	case 1:
		a.up += sign
	case -1:
		a.down += sign
	}
}

func (s *Store) applyVote(v *Vote) {
	k := voteKey(v.UserID, v.TitleID)
	a := s.votes[v.TitleID]
	if a == nil {
		a = &voteAgg{}
		s.votes[v.TitleID] = a
	}
	if old, ok := s.st.Votes[k]; ok {
		a.add(old, -1)
	}
	a.add(v, 1)
	s.st.Votes[k] = v
}

// rated returns the title with the live rating: the seed rating counts as
// Votes.Up+Votes.Down prior votes of Ratings.Site. Caller holds s.mu.
func (s *Store) rated(t *Title) Title {
	out := *t
	a := s.votes[t.ID]
	if a == nil {
		return out
	}
	n0 := t.Votes.Up + t.Votes.Down
	if a.n > 0 {
		out.Ratings.Site = (t.Ratings.Site*float64(n0) + float64(a.sum)) / float64(n0+a.n)
	}
	out.Votes.Up += a.up
	out.Votes.Down += a.down
	return out
}

// keepRating stops an edit from writing the live rating back as the seed one:
// ratings are not edited fields. Caller holds s.mu.
func (s *Store) keepRating(t *Title) {
	if cur, ok := s.st.Titles[t.ID]; ok {
		t.Ratings.Site, t.Votes = cur.Ratings.Site, cur.Votes
	}
}

// SetVote stores a member's vote; a zero vote stays as "nothing given".
func (s *Store) SetVote(v Vote) error {
	if v.Score < 0 || v.Score > 10 || v.Like < -1 || v.Like > 1 {
		return ErrBadVote
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[v.UserID]; !ok {
		return ErrNotFound
	}
	if _, ok := s.st.Titles[v.TitleID]; !ok {
		return ErrNotFound
	}
	if v.At.IsZero() {
		v.At = s.now().UTC()
	}
	// the score of a review is its author's vote: they change together (COMMUNITY_RND §3)
	if id, ok := s.reviewBy[voteKey(v.UserID, v.TitleID)]; ok {
		if v.Score == 0 {
			return ErrScoreInReview
		}
		r := *s.st.Reviews[id]
		r.Score = v.Score
		return s.commit(opReviewVote, reviewVoteEvent{Review: &r, Vote: &v})
	}
	return s.commit(opVote, &v)
}

// VoteOf is the member's current vote for a title.
func (s *Store) VoteOf(uid, tid int64) (Vote, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.st.Votes[voteKey(uid, tid)]
	if !ok {
		return Vote{}, false
	}
	return *v, true
}

// LiveVotes is the number of scores given on the site (not counting the seed).
func (s *Store) LiveVotes(tid int64) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.votes[tid]; a != nil {
		return a.n
	}
	return 0
}
