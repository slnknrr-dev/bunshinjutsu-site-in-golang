package store

import (
	"testing"
	"time"
)

// TestRefsGen: the reference generation moves with titles and references, the votes one with votes.
func TestRefsGen(t *testing.T) {
	s := open(t, t.TempDir())
	defer s.Close()
	u, _ := s.CreateUser(User{Login: "u", Email: "u@example.org"})
	ti, _ := s.PutTitle(Title{Slug: "1-x", Title: "X"})
	g, vg := s.RefsGen()
	s.PutSession(Session{Hash: "h", UserID: u.ID, Expires: time.Now().Add(time.Hour)})
	s.AddComment(Comment{Thread: ThreadKey(ti.ID, 0, 0), UserID: u.ID, Text: "hi", Status: CommentPublished})
	s.SaveWatch(Watch{UserID: u.ID, TitleID: ti.ID, Pos: 10, Dur: 100})
	s.PutSite(Site{Name: "N"}, u.ID)
	if g2, vg2 := s.RefsGen(); g2 != g || vg2 != vg {
		t.Fatal("unrelated events moved the reference generation")
	}
	s.SetVote(Vote{UserID: u.ID, TitleID: ti.ID, Score: 7})
	if g2, vg2 := s.RefsGen(); g2 != g || vg2 == vg {
		t.Fatal("a vote moves the votes generation only")
	}
	for i, step := range []func() error{
		func() error { return s.PutPerson(Person{Slug: "p", Name: "P"}) },
		func() error { _, err := s.PutTitle(Title{Slug: "2-y", Title: "Y"}); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		if g2, _ := s.RefsGen(); g2 == g {
			t.Fatalf("step %d did not move the generation", i)
		}
		g, _ = s.RefsGen()
	}
}
