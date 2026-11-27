package store

import "testing"

// TestSiteSurvivesJournalAndSnapshot: the site record is replayed from the journal and from a snapshot.
func TestSiteSurvivesJournalAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if (s.Site() != Site{}) {
		t.Fatal("a fresh base has no site settings")
	}
	if err := s.PutSite(Site{Name: "Kino", AccentStrict: "#123456", Lock: true}, 7); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, dir)
	if got := s.Site(); got.Name != "Kino" || got.AccentStrict != "#123456" || !got.Lock || got.By != 7 || got.Updated.IsZero() {
		t.Fatalf("from the journal: %+v", got)
	}
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, dir)
	defer s.Close()
	if got := s.Site(); got.Name != "Kino" || !got.Lock {
		t.Fatalf("from the snapshot: %+v", got)
	}
}
