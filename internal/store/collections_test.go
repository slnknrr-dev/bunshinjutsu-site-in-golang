package store

import "testing"

// TestCollections: items must exist and not repeat, ownership never moves, limits hold,
// deletion survives reopen (COMMUNITY_RND §4).
func TestCollections(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org"})
	t1, _ := s.PutTitle(Title{Slug: "x", Title: "X"})
	t2, _ := s.PutTitle(Title{Slug: "y", Title: "Y"})
	if _, err := s.SaveCollection(Collection{OwnerID: a.ID, Title: "c", Items: []int64{t1.ID, 99}}); err != ErrBadRef {
		t.Fatalf("unknown title: %v", err)
	}
	if _, err := s.SaveCollection(Collection{OwnerID: a.ID, Title: "c", Items: []int64{t1.ID, t1.ID}}); err != ErrBadRef {
		t.Fatalf("repeat: %v", err)
	}
	pub, _ := s.SaveCollection(Collection{OwnerID: a.ID, Title: "pub", Public: true, Items: []int64{t2.ID, t1.ID}})
	own, _ := s.SaveCollection(Collection{OwnerID: a.ID, Title: "own"})
	own.OwnerID = b.ID
	own.Items = []int64{t1.ID}
	if got, _ := s.SaveCollection(own); got.OwnerID != a.ID {
		t.Fatal("ownership moved")
	}
	if len(s.Collections(0)) != 1 || len(s.Collections(a.ID)) != 2 || len(s.Collections(b.ID)) != 0 {
		t.Fatalf("lists: public %d, a %d, b %d", len(s.Collections(0)), len(s.Collections(a.ID)), len(s.Collections(b.ID)))
	}
	if err := s.DeleteCollection(own.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxCollections-1; i++ {
		if _, err := s.SaveCollection(Collection{OwnerID: b.ID, Title: "n"}); err != nil {
			t.Fatal(err)
		}
	}
	s.SaveCollection(Collection{OwnerID: b.ID, Title: "last"})
	if _, err := s.SaveCollection(Collection{OwnerID: b.ID, Title: "over"}); err != ErrTooMany {
		t.Fatalf("over the limit: %v", err)
	}
	s.Close()
	s = open(t, dir)
	defer s.Close()
	if _, ok := s.CollectionByID(own.ID); ok {
		t.Fatal("deleted collection is back")
	}
	if c, _ := s.CollectionByID(pub.ID); len(c.Items) != 2 || c.Items[0] != t2.ID || !c.Public {
		t.Fatalf("after reopen: %+v", c)
	}
}
