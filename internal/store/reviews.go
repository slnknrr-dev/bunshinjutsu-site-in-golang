// Reviews and critiques of a title: one per member, its score is the member's
// vote, written together in one event (COMMUNITY_RND §3).
package store

import (
	"encoding/json"
	"slices"
	"time"
)

const (
	opReview     = "review"     // a review alone (moderation, helpful marks)
	opReviewVote = "reviewvote" // a review and its author's vote together
)

const (
	ReviewKind   = "review"
	CritiqueKind = "critique"

	ReviewPending   = "pending"
	ReviewPublished = "published"
	ReviewRejected  = "rejected"
	ReviewHidden    = "hidden"
)

type Review struct {
	ID      int64     `json:"id"`
	TitleID int64     `json:"title_id"`
	UserID  int64     `json:"user_id"`
	Kind    string    `json:"kind"`
	Score   int       `json:"score"`
	Text    string    `json:"text"`
	Status  string    `json:"status"`
	Helpful []int64   `json:"helpful,omitempty"` // members who marked it useful
	Created time.Time `json:"created"`
	Edited  time.Time `json:"edited,omitempty"`
	ModBy   int64     `json:"mod_by,omitempty"`
	ModNote string    `json:"mod_note,omitempty"`
}

type reviewVoteEvent struct {
	Review *Review `json:"review"`
	Vote   *Vote   `json:"vote"`
}

func (s *Store) applyReview(x *Review) {
	s.st.Reviews[x.ID] = x
	s.reviewBy[voteKey(x.UserID, x.TitleID)] = x.ID
	s.bump(opReview, x.ID)
}

func (s *Store) applyReviewVote(data json.RawMessage) error {
	var ev reviewVoteEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		return err
	}
	if ev.Review != nil {
		s.applyReview(ev.Review)
	}
	if ev.Vote != nil {
		s.applyVote(ev.Vote)
	}
	return nil
}

// SaveReview creates the member's review of a title or replaces it (one per
// pair: an ID of 0 for an existing pair edits it). The score becomes the vote.
func (s *Store) SaveReview(r Review) (Review, error) {
	if r.Score < 1 || r.Score > 10 {
		return Review{}, ErrBadVote
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[r.UserID]; !ok {
		return Review{}, ErrNotFound
	}
	if _, ok := s.st.Titles[r.TitleID]; !ok {
		return Review{}, ErrNotFound
	}
	now := s.now().UTC()
	if id, ok := s.reviewBy[voteKey(r.UserID, r.TitleID)]; ok {
		old := s.st.Reviews[id]
		r.ID, r.Created, r.Helpful, r.Edited = id, old.Created, old.Helpful, now
	} else {
		r.ID, r.Created = s.maxID[opReview]+1, now
	}
	v := Vote{UserID: r.UserID, TitleID: r.TitleID}
	if old, ok := s.st.Votes[voteKey(r.UserID, r.TitleID)]; ok {
		v = *old
	}
	v.Score, v.At = r.Score, now
	return r, s.commit(opReviewVote, reviewVoteEvent{Review: &r, Vote: &v})
}

// SetReviewStatus records a moderation decision.
func (s *Store) SetReviewStatus(id int64, status string, by int64, note string) (Review, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.Reviews[id]
	if !ok {
		return Review{}, ErrNotFound
	}
	r := *old
	r.Status, r.ModBy, r.ModNote = status, by, note
	return r, s.commit(opReview, &r)
}

// ToggleHelpful marks or unmarks a review as useful; authors cannot mark their own.
func (s *Store) ToggleHelpful(id, uid int64) (Review, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.Reviews[id]
	if !ok || old.Status != ReviewPublished {
		return Review{}, ErrNotFound
	}
	if old.UserID == uid {
		return Review{}, ErrConflict
	}
	r := *old
	if i := slices.Index(r.Helpful, uid); i >= 0 {
		r.Helpful = slices.Delete(slices.Clone(r.Helpful), i, i+1)
	} else {
		r.Helpful = append(slices.Clone(r.Helpful), uid)
	}
	return r, s.commit(opReview, &r)
}

func (s *Store) ReviewByID(id int64) (Review, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.st.Reviews[id]
	if !ok {
		return Review{}, false
	}
	return *r, true
}

// ReviewOf is the member's own review of a title.
func (s *Store) ReviewOf(uid, tid int64) (Review, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.reviewBy[voteKey(uid, tid)]
	if !ok {
		return Review{}, false
	}
	return *s.st.Reviews[id], true
}

// Reviews lists what a viewer sees for a title: published ones, the viewer's
// own in any status, and (all=true, staff) everything. Critiques first, then newest.
func (s *Store) Reviews(tid, viewer int64, all bool) []Review {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Review
	for _, r := range s.st.Reviews {
		if r.TitleID == tid && (r.Status == ReviewPublished || all || (viewer != 0 && r.UserID == viewer)) {
			out = append(out, *r)
		}
	}
	sortReviews(out)
	return out
}

// ReviewsBy lists a member's reviews; published only unless all=true.
func (s *Store) ReviewsBy(uid int64, all bool) []Review {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Review
	for _, r := range s.st.Reviews {
		if r.UserID == uid && (all || r.Status == ReviewPublished) {
			out = append(out, *r)
		}
	}
	sortReviews(out)
	return out
}

// PendingReviews is the moderation queue, oldest first.
func (s *Store) PendingReviews() []Review {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Review
	for _, r := range s.st.Reviews {
		if r.Status == ReviewPending {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(a, b Review) int { return int(a.ID - b.ID) })
	return out
}

func sortReviews(out []Review) {
	slices.SortFunc(out, func(a, b Review) int {
		if (a.Kind == CritiqueKind) != (b.Kind == CritiqueKind) {
			if a.Kind == CritiqueKind {
				return -1
			}
			return 1
		}
		return int(b.ID - a.ID)
	})
}
