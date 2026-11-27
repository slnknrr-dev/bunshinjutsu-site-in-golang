package store

import "testing"

// TestPagePosts: order per owner, visibility by status, likes and persistence (PERSONA_RND §3).
func TestPagePosts(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org"})
	ti, _ := s.PutTitle(Title{Slug: "x", Title: "X"})
	if _, err := s.AddPagePost(PagePost{Owner: "p:kim", UserID: a.ID, Kind: "thought", Text: "x", Illus: &Moment{TitleID: 99}}); err != ErrBadRef {
		t.Fatalf("illustration of a missing title: %v", err)
	}
	p1, _ := s.AddPagePost(PagePost{Owner: "p:kim", UserID: a.ID, Kind: "thought", Text: "first", Status: PubPublished, Illus: &Moment{TitleID: ti.ID, T: 90}})
	p2, _ := s.AddPagePost(PagePost{Owner: "p:kim", UserID: b.ID, Kind: "text", Text: "pending", Status: PubPending})
	s.AddPagePost(PagePost{Owner: "s:kumo", UserID: a.ID, Kind: "text", Text: "studio", Status: PubPublished})
	if _, err := s.TogglePostLike(p1.ID, a.ID); err != ErrConflict {
		t.Fatalf("own like: %v", err)
	}
	if _, err := s.TogglePostLike(p2.ID, a.ID); err != ErrNotFound {
		t.Fatalf("like of a pending post: %v", err)
	}
	s.TogglePostLike(p1.ID, b.ID)
	check := func(s *Store, when string) {
		t.Helper()
		if got := s.PagePosts("p:kim", 0, false); len(got) != 1 || got[0].ID != p1.ID || len(got[0].Likes) != 1 || got[0].Illus.T != 90 {
			t.Fatalf("%s: guest sees %+v", when, got)
		}
		if got := s.PagePosts("p:kim", b.ID, false); len(got) != 2 || got[0].ID != p2.ID {
			t.Fatalf("%s: the author sees own pending first: %+v", when, got)
		}
		if len(s.PendingPagePosts()) != 1 || len(s.PagePosts("s:kumo", 0, false)) != 1 {
			t.Fatalf("%s: queue or studio", when)
		}
	}
	check(s, "live")
	s.Close()
	s = open(t, dir)
	s.Compact()
	s.Close()
	s = open(t, dir)
	defer s.Close()
	check(s, "after snapshot")
}
