package store

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestCommitRef(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ti, _ := s.PutTitle(Title{Slug: "1-x", Title: "X"})
	s.PutStudio(Studio{Slug: "gt", Name: "GT", Kind: StudioDub})

	// create
	p := &Person{Slug: "kim", Name: "Ким", Version: 1}
	r, err := s.CommitRef(p, 0, RefRev{UserID: 1, Kind: RevCreate, Status: RevApplied})
	if err != nil || r.Entity != RefPerson || r.Key != "kim" || r.ID != 1 || len(r.After) == 0 {
		t.Fatalf("create: %v %+v", err, r)
	}
	if _, err := s.CommitRef(&Person{Slug: "kim"}, 0, RefRev{Kind: RevCreate}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second create: %v", err)
	}

	// edit with optimistic locking
	before, _ := json.Marshal(p)
	p2 := *p
	p2.Name, p2.Version = "Ким Хан", 2
	if _, err := s.CommitRef(&p2, 1, RefRev{Kind: RevEdit, Status: RevApplied, Before: before, Fields: []string{"name"}}); err != nil {
		t.Fatal(err)
	}
	stale := p2
	stale.Version = 3
	if _, err := s.CommitRef(&stale, 1, RefRev{Kind: RevEdit}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err := s.CommitRef(&Person{Slug: "nobody"}, 0, RefRev{Kind: RevEdit}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("edit of a missing entity: %v", err)
	}

	// references are checked
	if _, err := s.CommitRef(&Character{Slug: "haru-1", TitleID: ti.ID, Original: "nope"}, 0, RefRev{Kind: RevCreate}); !errors.Is(err, ErrBadRef) {
		t.Fatalf("bad original: %v", err)
	}
	s.CommitRef(&Character{Slug: "haru-1", TitleID: ti.ID, Original: "kim", Version: 1}, 0, RefRev{Kind: RevCreate, Status: RevApplied, TitleID: ti.ID})

	// a dub create gets an ID; a pending revision does not touch the entity
	d := &Dub{TitleID: ti.ID, Studio: "gt", Kind: "dub", Cast: []DubVoice{{"kim", "haru-1"}}, Version: 1}
	r, err = s.CommitRef(d, 0, RefRev{Kind: RevCreate, Status: RevApplied, TitleID: ti.ID})
	if err != nil || r.Key != "1" {
		t.Fatalf("dub create: %v %q", err, r.Key)
	}
	pending, err := s.CommitRef(nil, 0, RefRev{Entity: RefPerson, Key: "kim", Kind: RevEdit, Status: RevPending, After: []byte(`{"slug":"kim","name":"X"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Person("kim"); got.Name != "Ким Хан" {
		t.Fatal("a pending revision changed the entity")
	}
	if _, err := s.CommitRef(nil, 0, RefRev{Entity: "planet"}); !errors.Is(err, ErrBadRef) {
		t.Fatalf("unknown entity: %v", err)
	}
	s.Close()

	// journal replay, then snapshot
	for i := 0; i < 2; i++ {
		s = open(t, dir)
		got, _ := s.Person("kim")
		if got.Name != "Ким Хан" || got.Version != 2 || len(s.RefRevsOf(RefPerson, "kim")) != 3 ||
			len(s.PendingRefRevs()) != 1 || s.PendingRefRevs()[0].ID != pending.ID || len(s.RefRevsOfTitle(ti.ID)) != 2 {
			t.Fatalf("pass %d: %+v, %d revs", i, got, len(s.RefRevsOf(RefPerson, "kim")))
		}
		if i == 0 {
			if err := s.Compact(); err != nil {
				t.Fatal(err)
			}
		}
		s.Close()
	}
}
