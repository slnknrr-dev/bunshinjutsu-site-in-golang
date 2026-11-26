package store

import (
	"errors"
	"testing"
)

func TestLeadsPersistAndTransitions(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ti, _ := s.PutTitle(Title{Slug: "1-x", Title: "X"})
	if _, err := s.ApplyLead(Lead{TitleID: 99, UserID: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lead for a missing title: %v", err)
	}
	l, err := s.ApplyLead(Lead{TitleID: ti.ID, UserID: 1, Note: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyLead(Lead{TitleID: ti.ID, UserID: 1}); !errors.Is(err, ErrLeadExists) {
		t.Fatalf("duplicate application: %v", err)
	}
	if _, err := s.SetLeadStatus(l.ID, LeadActive, 2, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetLeadStatus(l.ID, LeadRejected, 2, ""); !errors.Is(err, ErrStale) {
		t.Fatalf("active → rejected must be refused: %v", err)
	}
	s.Close()

	s = open(t, dir) // journal replay
	if !s.IsLead(ti.ID, 1) {
		t.Fatal("lead lost on replay")
	}
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, dir) // snapshot
	defer s.Close()
	if !s.IsLead(ti.ID, 1) || len(s.LeadsBy(1)) != 1 {
		t.Fatal("lead lost in the snapshot")
	}
	s.SetLeadStatus(l.ID, LeadLeft, 1, "")
	if _, err := s.ApplyLead(Lead{TitleID: ti.ID, UserID: 1}); err != nil {
		t.Fatalf("re-application after leaving: %v", err)
	}
}
