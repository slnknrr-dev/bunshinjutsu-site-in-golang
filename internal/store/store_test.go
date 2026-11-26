package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPersistAndReplay(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	u, err := s.CreateUser(User{Login: "Sakura", Email: "s@example.org", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(User{Login: "sakura", Email: "other@example.org"}); err != ErrConflict {
		t.Fatalf("login must be unique case-insensitively, got %v", err)
	}
	u.Verified = true
	if err := s.PutUser(u); err != nil {
		t.Fatal(err)
	}
	ti, _ := s.PutTitle(Title{Slug: "1-x", Title: "X"})
	c, _ := s.AddComment(Comment{Thread: ThreadKey(ti.ID, 0, 0), UserID: u.ID, Text: "hi", Status: CommentPending})
	s.Close()

	s = open(t, dir)
	defer s.Close()
	got, ok := s.UserByEmail("S@EXAMPLE.ORG")
	if !ok || !got.Verified || got.ID != u.ID {
		t.Fatalf("user not restored: %+v", got)
	}
	if n := len(s.Pending()); n != 1 {
		t.Fatalf("pending = %d", n)
	}
	// IDs continue after the restored maximum
	c2, _ := s.AddComment(Comment{Thread: c.Thread, UserID: u.ID, Text: "2", Status: CommentPublished})
	if c2.ID != c.ID+1 {
		t.Fatalf("id = %d, want %d", c2.ID, c.ID+1)
	}
}

func TestTornLastLineIsDropped(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.CreateUser(User{Login: "a", Email: "a@x"})
	s.Close()
	f, _ := os.OpenFile(filepath.Join(dir, journalFile), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":2,"op":"user","data":{"id":2,"lo`) // crash mid-write
	f.Close()

	s = open(t, dir)
	if s.UserCount() != 1 {
		t.Fatalf("users = %d", s.UserCount())
	}
	if _, err := s.CreateUser(User{Login: "b", Email: "b@x"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open(t, dir) // the journal must be clean again
	defer s.Close()
	if s.UserCount() != 2 {
		t.Fatalf("users after reopen = %d", s.UserCount())
	}
}

func TestCorruptionInTheMiddleFails(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, journalFile), []byte("garbage\n{\"seq\":1,\"op\":\"user\",\"data\":{\"id\":1}}\n"), 0o644)
	if _, err := Open(dir, Options{NoSync: true}); err == nil {
		t.Fatal("expected an error for a corrupted journal")
	}
}

func TestCompactDropsExpiredAndKeepsState(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s, _ := Open(dir, Options{NoSync: true, Now: func() time.Time { return now }})
	u, _ := s.CreateUser(User{Login: "a", Email: "a@x"})
	s.PutSession(Session{Hash: "live", UserID: u.ID, Expires: now.Add(time.Hour)})
	s.PutSession(Session{Hash: "dead", UserID: u.ID, Expires: now.Add(-time.Hour)})
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	s.CreateUser(User{Login: "b", Email: "b@x"}) // lands in the fresh journal
	s.Close()

	s, _ = Open(dir, Options{NoSync: true, Now: func() time.Time { return now }})
	defer s.Close()
	if s.UserCount() != 2 {
		t.Fatalf("users = %d", s.UserCount())
	}
	if _, ok := s.SessionByHash("live"); !ok {
		t.Fatal("live session lost")
	}
	if len(s.SessionsOf(u.ID)) != 1 {
		t.Fatal("expired session kept")
	}
}

func TestTokensAreSingleUse(t *testing.T) {
	now := time.Now()
	s, _ := Open(t.TempDir(), Options{NoSync: true, Now: func() time.Time { return now }})
	defer s.Close()
	s.PutToken(Token{Hash: "h", Kind: "reset", UserID: 1, Expires: now.Add(time.Hour)})
	if _, ok, _ := s.TakeToken("h", "confirm"); ok {
		t.Fatal("wrong kind accepted")
	}
	if _, ok, _ := s.TakeToken("h", "reset"); !ok {
		t.Fatal("valid token rejected")
	}
	if _, ok, _ := s.TakeToken("h", "reset"); ok {
		t.Fatal("token reused")
	}
	s.PutToken(Token{Hash: "old", Kind: "reset", UserID: 1, Expires: now.Add(-time.Second)})
	if _, ok, _ := s.TakeToken("old", "reset"); ok {
		t.Fatal("expired token accepted")
	}
}

func TestThreadVisibility(t *testing.T) {
	s, _ := Open(t.TempDir(), Options{NoSync: true})
	defer s.Close()
	s.AddComment(Comment{Thread: "t1", UserID: 1, Text: "pub", Status: CommentPublished})
	s.AddComment(Comment{Thread: "t1", UserID: 2, Text: "mine", Status: CommentPending})
	s.AddComment(Comment{Thread: "t1", UserID: 3, Text: "gone", Status: CommentRejected})
	if n := len(s.Thread("t1", 0, false)); n != 1 {
		t.Fatalf("guest sees %d", n)
	}
	if n := len(s.Thread("t1", 2, false)); n != 2 {
		t.Fatalf("author sees %d", n)
	}
	if n := len(s.Thread("t1", 9, true)); n != 2 {
		t.Fatalf("staff sees %d", n)
	}
}

func TestCommitEditIsOneEvent(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ti, _ := s.PutTitle(Title{Slug: "1-x", Title: "X"})
	next := ti
	next.Title, next.Version = "Y", 1
	if _, _, err := s.CommitEdit(&next, 0, Revision{Kind: RevEdit, Status: RevApplied, Before: ti, After: next}, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CommitEdit(&next, 0, Revision{Kind: RevEdit}, ""); err != ErrStale {
		t.Fatalf("stale version accepted: %v", err)
	}
	if _, _, err := s.CommitEdit(nil, 0, Revision{TitleID: 99}, ""); err != ErrNotFound {
		t.Fatalf("revision of a missing title accepted: %v", err)
	}
	created, rev, _ := s.CommitEdit(&Title{Title: "Z"}, 0, Revision{Kind: RevCreate}, "zed")
	if created.Slug != "2-zed" || rev.After.Slug != "2-zed" || rev.TitleID != 2 {
		t.Fatalf("create: %q %q %d", created.Slug, rev.After.Slug, rev.TitleID)
	}
	s.Close()
	s = open(t, dir)
	defer s.Close()
	got, _ := s.TitleByID(ti.ID)
	if got.Title != "Y" || len(s.RevisionsOf(ti.ID)) != 1 {
		t.Fatal("edit not replayed")
	}
}
