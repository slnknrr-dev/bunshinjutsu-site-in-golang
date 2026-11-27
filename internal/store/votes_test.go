package store

import (
	"math"
	"testing"
)

// TestVotesAndSiteRating: one vote per member, the seed counts as prior votes,
// edits never write the live rating back, and all of it survives reopen (COMMUNITY_RND §2).
func TestVotesAndSiteRating(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org"})
	ti, err := s.PutTitle(Title{Slug: "x", Title: "X", Ratings: Ratings{Site: 8}, Votes: Votes{Up: 3, Down: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetVote(Vote{UserID: a.ID, TitleID: ti.ID, Score: 11}); err != ErrBadVote {
		t.Fatalf("score 11: %v", err)
	}
	if err := s.SetVote(Vote{UserID: a.ID, TitleID: 99, Score: 5}); err != ErrNotFound {
		t.Fatalf("unknown title: %v", err)
	}
	s.SetVote(Vote{UserID: a.ID, TitleID: ti.ID, Score: 3, Like: 1})
	s.SetVote(Vote{UserID: a.ID, TitleID: ti.ID, Score: 4, Like: 1}) // changed, not added
	s.SetVote(Vote{UserID: b.ID, TitleID: ti.ID, Like: -1})          // like only: no score
	want := (8.0*4 + 4) / 5
	check := func(s *Store, when string) {
		t.Helper()
		got, _ := s.TitleByID(ti.ID)
		if math.Abs(got.Ratings.Site-want) > 1e-9 || got.Votes.Up != 4 || got.Votes.Down != 2 {
			t.Fatalf("%s: site %.3f (want %.3f), up %d, down %d", when, got.Ratings.Site, want, got.Votes.Up, got.Votes.Down)
		}
		if s.LiveVotes(ti.ID) != 1 {
			t.Fatalf("%s: live votes %d", when, s.LiveVotes(ti.ID))
		}
	}
	check(s, "live")

	// an edit of the title carries the live rating in; the seed one must stay
	cur, _ := s.TitleByID(ti.ID)
	cur.Title = "X2"
	if _, err := s.PutTitle(cur); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CommitEdit(&cur, cur.Version, Revision{UserID: a.ID, Kind: RevEdit, Status: RevApplied}, ""); err != nil {
		t.Fatal(err)
	}
	check(s, "after edits")

	s.Close()
	s = open(t, dir)
	check(s, "after reopen")
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open(t, dir)
	defer s.Close()
	check(s, "after snapshot")
	if v, ok := s.VoteOf(a.ID, ti.ID); !ok || v.Score != 4 || v.Like != 1 {
		t.Fatalf("vote of a: %+v", v)
	}
}
