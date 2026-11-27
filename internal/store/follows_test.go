package store

import (
	"slices"
	"testing"
	"time"
)

// TestFollows: toggling, follower order and both directions survive the journal and the snapshot (FEED_RND §2).
func TestFollows(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	o := Options{NoSync: true, Now: func() time.Time { clock = clock.Add(time.Second); return clock }}
	s, _ := Open(dir, o)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org"})
	c, _ := s.CreateUser(User{Login: "c", Email: "c@example.org"})
	if _, err := s.ToggleFollow(a.ID, "nonsense"); err != ErrBadRef {
		t.Fatalf("bad target: %v", err)
	}
	for _, u := range []int64{c.ID, b.ID} {
		if on, err := s.ToggleFollow(u, "u:1"); !on || err != nil {
			t.Fatalf("follow: %v %v", on, err)
		}
	}
	s.ToggleFollow(b.ID, "p:kim")
	if on, _ := s.ToggleFollow(b.ID, "p:kim"); on {
		t.Fatal("second toggle must unfollow")
	}
	s.ToggleFollow(b.ID, "t:3")
	check := func(s *Store, when string) {
		t.Helper()
		if got := s.Followers("u:1"); !slices.Equal(got, []int64{c.ID, b.ID}) {
			t.Fatalf("%s: followers %v", when, got)
		}
		if len(s.Followers("p:kim")) != 0 || !s.Follows(b.ID, "t:3") || s.Follows(a.ID, "t:3") {
			t.Fatalf("%s: follows", when)
		}
		if f := s.Following(b.ID); len(f) != 2 || f[0].Target != "t:3" {
			t.Fatalf("%s: following %+v", when, f)
		}
	}
	check(s, "live")
	s.Close()
	s, _ = Open(dir, o)
	check(s, "after reopen")
	s.Compact()
	s.Close()
	s, _ = Open(dir, o)
	defer s.Close()
	check(s, "after snapshot")
}
