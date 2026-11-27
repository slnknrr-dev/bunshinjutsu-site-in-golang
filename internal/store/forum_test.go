package store

import (
	"testing"
	"time"
)

// TestForum: a topic and its first post are one event, the last-post time and post
// order are derived, a closed topic refuses replies, hidden posts are not counted,
// and everything survives the journal and the snapshot (COMMUNITY_RND §5).
func TestForum(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	o := Options{NoSync: true, Now: func() time.Time { clock = clock.Add(time.Minute); return clock }}
	s, _ := Open(dir, o)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	sec, _ := s.PutSection(ForumSection{Title: "S", Order: 1})
	if _, _, err := s.NewTopic(Topic{SectionID: 99, UserID: a.ID, Title: "x"}, "x"); err != ErrNotFound {
		t.Fatalf("unknown section: %v", err)
	}
	old, _, _ := s.NewTopic(Topic{SectionID: sec.ID, UserID: a.ID, Title: "old"}, "first")
	top, p1, _ := s.NewTopic(Topic{SectionID: sec.ID, UserID: a.ID, Title: "new"}, "first")
	p2, _ := s.AddPost(Post{TopicID: old.ID, UserID: a.ID, Text: "reply"}) // bumps "old" above "new"
	if got := s.Topics(sec.ID); got[0].ID != old.ID || got[0].Posts != 2 || !got[0].LastAt.Equal(p2.Created) {
		t.Fatalf("order by last post: %+v", got)
	}
	top.Pinned = true
	s.PutTopic(top)
	if got := s.Topics(sec.ID); got[0].ID != top.ID {
		t.Fatal("pinned topic not first")
	}
	s.SetPostHidden(p2.ID, true, a.ID)
	if st := s.SectionStats()[sec.ID]; st != [2]int{2, 2} {
		t.Fatalf("stats with a hidden post: %v", st)
	}
	if ps, n := s.Posts(old.ID, 0, false, 0, 30); n != 1 || len(ps) != 1 {
		t.Fatalf("guest sees %d posts", n)
	}
	if _, n := s.Posts(old.ID, a.ID, false, 0, 30); n != 2 {
		t.Fatal("the author must see their hidden post")
	}
	old.Closed = true
	s.PutTopic(old)
	if _, err := s.AddPost(Post{TopicID: old.ID, UserID: a.ID, Text: "late"}); err != ErrConflict {
		t.Fatalf("reply to a closed topic: %v", err)
	}
	for i := 0; i < 5; i++ {
		s.AddPost(Post{TopicID: top.ID, UserID: a.ID, Text: "r"})
	}
	check := func(s *Store, when string) {
		t.Helper()
		ps, n := s.Posts(top.ID, 0, false, 2, 3)
		if n != 6 || len(ps) != 3 || ps[0].ID <= p1.ID || ps[0].ID > ps[1].ID {
			t.Fatalf("%s: page of posts %d/%d %+v", when, len(ps), n, ps)
		}
		if got := s.Topics(sec.ID); got[0].ID != top.ID || !got[1].Closed || got[0].Posts != 6 {
			t.Fatalf("%s: topics %+v", when, got)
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
