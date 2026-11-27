package store

import "testing"

// TestReviews: one review per member and title, its score is the vote, helpful
// marks toggle (not on one's own), statuses and everything survive reopen (COMMUNITY_RND §3).
func TestReviews(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org"})
	ti, _ := s.PutTitle(Title{Slug: "x", Title: "X"})

	if _, err := s.SaveReview(Review{TitleID: ti.ID, UserID: a.ID, Score: 0, Text: "x"}); err != ErrBadVote {
		t.Fatalf("score 0: %v", err)
	}
	s.SetVote(Vote{UserID: a.ID, TitleID: ti.ID, Like: 1})
	r1, err := s.SaveReview(Review{TitleID: ti.ID, UserID: a.ID, Kind: ReviewKind, Score: 7, Text: "first", Status: ReviewPublished})
	if err != nil {
		t.Fatal(err)
	}
	r2, _ := s.SaveReview(Review{TitleID: ti.ID, UserID: a.ID, Kind: ReviewKind, Score: 9, Text: "second", Status: ReviewPublished})
	if r2.ID != r1.ID || r2.Edited.IsZero() {
		t.Fatalf("second save must edit the first: %d vs %d", r2.ID, r1.ID)
	}
	if v, _ := s.VoteOf(a.ID, ti.ID); v.Score != 9 || v.Like != 1 {
		t.Fatalf("vote after review: %+v (the like must stay)", v)
	}
	// stars change the review's score; taking the score back is refused
	if err := s.SetVote(Vote{UserID: a.ID, TitleID: ti.ID, Score: 6, Like: 1}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.ReviewOf(a.ID, ti.ID); r.Score != 6 {
		t.Fatalf("review score after a star vote: %d", r.Score)
	}
	if err := s.SetVote(Vote{UserID: a.ID, TitleID: ti.ID, Like: 1}); err != ErrScoreInReview {
		t.Fatalf("taking the score back: %v", err)
	}

	if _, err := s.ToggleHelpful(r1.ID, a.ID); err != ErrConflict {
		t.Fatalf("own helpful: %v", err)
	}
	s.ToggleHelpful(r1.ID, b.ID)
	if r, _ := s.ReviewByID(r1.ID); len(r.Helpful) != 1 {
		t.Fatalf("helpful = %v", r.Helpful)
	}
	s.ToggleHelpful(r1.ID, b.ID)
	if r, _ := s.ReviewByID(r1.ID); len(r.Helpful) != 0 {
		t.Fatalf("helpful after untoggle = %v", r.Helpful)
	}

	crit, _ := s.SaveReview(Review{TitleID: ti.ID, UserID: b.ID, Kind: CritiqueKind, Score: 4, Text: "long", Status: ReviewPending})
	if got := s.Reviews(ti.ID, 0, false); len(got) != 1 || got[0].ID != r1.ID {
		t.Fatalf("guest sees %d reviews", len(got))
	}
	if got := s.Reviews(ti.ID, b.ID, false); len(got) != 2 || got[0].ID != crit.ID {
		t.Fatalf("the author sees own pending critique first: %+v", got)
	}
	if len(s.PendingReviews()) != 1 {
		t.Fatal("pending queue")
	}
	if _, err := s.ToggleHelpful(crit.ID, a.ID); err != ErrNotFound {
		t.Fatalf("helpful on a pending critique: %v", err)
	}
	s.SetReviewStatus(crit.ID, ReviewPublished, a.ID, "ok")

	s.Close()
	s = open(t, dir)
	s.Compact()
	s.Close()
	s = open(t, dir)
	defer s.Close()
	if got := s.Reviews(ti.ID, 0, false); len(got) != 2 || got[0].Kind != CritiqueKind || got[0].ModNote != "ok" {
		t.Fatalf("after reopen: %+v", got)
	}
	if r, ok := s.ReviewOf(a.ID, ti.ID); !ok || r.Text != "second" || r.Score != 6 {
		t.Fatalf("own review after reopen: %+v", r)
	}
	if s.LiveVotes(ti.ID) != 2 {
		t.Fatalf("live votes = %d", s.LiveVotes(ti.ID))
	}
	if _, err := s.SaveReview(Review{TitleID: ti.ID, UserID: b.ID, Kind: ReviewKind, Score: 5, Text: "x", Status: ReviewPublished}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.ReviewOf(b.ID, ti.ID); r.ID != crit.ID {
		t.Fatal("a review after a critique must replace it")
	}
}
