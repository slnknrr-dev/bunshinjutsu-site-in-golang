package store

import "testing"

// TestPicturesSurviveJournalAndSnapshot: pictures replay from the journal and a snapshot;
// a record without files is removed; stills are capped.
func TestPicturesSurviveJournalAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if _, ok := s.Picture(PicTitle, "x"); ok {
		t.Fatal("a fresh base has no pictures")
	}
	stills := []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg", "g.jpg"}
	if err := s.PutPicture(Picture{Kind: PicTitle, Slug: "x", Main: "p.jpg", Stills: stills, Credit: "Commons"}, 3); err != nil {
		t.Fatal(err)
	}
	if err := s.PutPicture(Picture{Kind: PicPerson, Slug: "y", Main: "q.jpg"}, 3); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, dir)
	if p, ok := s.Picture(PicTitle, "x"); !ok || p.Main != "p.jpg" || len(p.Stills) != MaxStills || p.Credit != "Commons" || p.By != 3 {
		t.Fatalf("from the journal: %+v", p)
	}
	if err := s.PutPicture(Picture{Kind: PicPerson, Slug: "y"}, 3); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Picture(PicPerson, "y"); ok {
		t.Fatal("an empty record must be removed")
	}
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, dir)
	defer s.Close()
	if p, ok := s.Picture(PicTitle, "x"); !ok || p.Main != "p.jpg" {
		t.Fatalf("from the snapshot: %+v", p)
	}
	if f := s.PictureFiles(); len(f) != 1+MaxStills || !f["p.jpg"] || f["q.jpg"] {
		t.Fatalf("files: %v", f)
	}
}
