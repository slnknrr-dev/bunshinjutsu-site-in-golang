package seed

import (
	"testing"

	"bunshinjutsu/internal/store"
)

func TestLoadAll(t *testing.T) {
	s, err := store.Open(t.TempDir(), store.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n, err := Load(s); err != nil || n != 48 {
		t.Fatalf("load: %d %v", n, err)
	}
	if s.PeopleCount() != 35 || len(s.Studios()) != 8 || len(s.Characters()) != 144 || len(s.Dubs(0)) != 85 || len(s.AllCredits()) != 48 {
		t.Fatalf("people %d, studios %d, characters %d, dubs %d, credits %d",
			s.PeopleCount(), len(s.Studios()), len(s.Characters()), len(s.Dubs(0)), len(s.AllCredits()))
	}
	if n, _ := Load(s); n != 0 || s.PeopleCount() != 35 {
		t.Fatal("second load must be a no-op")
	}
}
