package store

import (
	"errors"
	"testing"
)

func TestPeopleRefsAndPersist(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ti, _ := s.PutTitle(Title{Slug: "1-x", Title: "X"})
	if err := s.PutCredits(Credits{TitleID: ti.ID, Director: "nobody"}); !errors.Is(err, ErrBadRef) {
		t.Fatalf("credits with a missing person: %v", err)
	}
	s.PutPerson(Person{Slug: "kim", Name: "Ким", Roles: []string{RoleDirector, RoleActor}})
	s.PutPerson(Person{Slug: "olga", Name: "Ольга", Roles: []string{RoleDubber}})
	s.PutStudio(Studio{Slug: "gt", Name: "GT", Kind: StudioDub})
	if err := s.PutCharacter(Character{Slug: "haru-1", Name: "Хару", TitleID: ti.ID, Original: "kim"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutCredits(Credits{TitleID: ti.ID, Director: "kim"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutDub(Dub{TitleID: ti.ID, Studio: "gt", Cast: []DubVoice{{"olga", "nope"}}}); !errors.Is(err, ErrBadRef) {
		t.Fatalf("dub with a missing character: %v", err)
	}
	d, err := s.PutDub(Dub{TitleID: ti.ID, Studio: "gt", Kind: "dub", Cast: []DubVoice{{"olga", "haru-1"}}})
	if err != nil || d.ID != 1 {
		t.Fatalf("dub: %v %d", err, d.ID)
	}
	s.Close()

	for _, compact := range []bool{false, true} {
		s = open(t, dir)
		if s.CreditsOf(ti.ID).Director != "kim" || len(s.CharactersOf(ti.ID)) != 1 || len(s.Dubs(ti.ID)) != 1 || s.PeopleCount() != 2 {
			t.Fatalf("lost after reopen (compact=%v)", compact)
		}
		if compact {
			s.Close()
			break
		}
		if err := s.Compact(); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
}
