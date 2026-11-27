package store

import (
	"errors"
	"testing"
)

// TestOneProcessPerBase: a second Open of the same folder fails until the first is closed (AUTH_RND §2).
func TestOneProcessPerBase(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if _, err := Open(dir, Options{NoSync: true}); !errors.Is(err, ErrLocked) {
		t.Fatalf("second open: %v, want ErrLocked", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := open(t, dir)
	s2.Close()
}
