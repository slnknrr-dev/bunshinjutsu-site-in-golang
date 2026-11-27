package store

import "testing"

// TestQuotes: references are checked, order and visibility, persistence (PERSONA_RND §4).
func TestQuotes(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	ti, _ := s.PutTitle(Title{Slug: "x", Title: "X"})
	s.PutPerson(Person{Slug: "kim", Name: "Kim"})
	if _, err := s.AddQuote(Quote{Person: "nobody", UserID: a.ID, Text: "x", At: Moment{TitleID: ti.ID}}); err != ErrBadRef {
		t.Fatalf("unknown person: %v", err)
	}
	if _, err := s.AddQuote(Quote{Person: "kim", UserID: a.ID, Text: "x", At: Moment{TitleID: 99}}); err != ErrBadRef {
		t.Fatalf("unknown title: %v", err)
	}
	q1, _ := s.AddQuote(Quote{Person: "kim", UserID: a.ID, Text: "one", At: Moment{TitleID: ti.ID, T: 61}, Status: PubPublished})
	q2, _ := s.AddQuote(Quote{Person: "kim", UserID: a.ID, Text: "two", At: Moment{TitleID: ti.ID}, Status: PubPending})
	s.Close()
	s = open(t, dir)
	s.Compact()
	s.Close()
	s = open(t, dir)
	defer s.Close()
	if got := s.Quotes("kim", 0, false); len(got) != 1 || got[0].ID != q1.ID || got[0].At.T != 61 {
		t.Fatalf("guest: %+v", got)
	}
	if got := s.Quotes("kim", a.ID, false); len(got) != 2 || got[0].ID != q2.ID {
		t.Fatalf("author: %+v", got)
	}
	if p := s.PendingQuotes(); len(p) != 1 || p[0].ID != q2.ID {
		t.Fatalf("queue: %+v", p)
	}
}
