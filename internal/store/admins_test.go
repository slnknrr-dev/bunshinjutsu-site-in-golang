package store

import (
	"errors"
	"sync"
	"testing"
)

// TestKeepLastAdmin: the admin panel cannot leave a site without an active administrator,
// even when two admins demote each other at the same moment (AUTH_RND §2).
func TestKeepLastAdmin(t *testing.T) {
	s := open(t, t.TempDir())
	defer s.Close()
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org", Role: "admin"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org", Role: "admin"})
	if s.ActiveAdmins() != 2 {
		t.Fatalf("admins = %d", s.ActiveAdmins())
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, u := range []User{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u.Role = "user"
			errs[i] = s.PutUserKeepAdmin(u)
		}()
	}
	wg.Wait()
	ok, last := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrLastAdmin):
			last++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || last != 1 || s.ActiveAdmins() != 1 {
		t.Fatalf("ok = %d, refused = %d, admins = %d", ok, last, s.ActiveAdmins())
	}
	// a ban counts too; a banned admin is not active
	left, _ := s.UserByLogin("a")
	if left.Role != "admin" {
		left, _ = s.UserByLogin("b")
	}
	left.Banned = true
	if err := s.PutUserKeepAdmin(left); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("ban of the last admin: %v", err)
	}
	if err := s.PutUser(left); err != nil || s.ActiveAdmins() != 0 {
		t.Fatalf("PutUser (command line) must not guard: %v, admins = %d", err, s.ActiveAdmins())
	}
	// a site without admins: no guard applies to appointing one
	left.Banned = false
	if err := s.PutUserKeepAdmin(left); err != nil || s.ActiveAdmins() != 1 {
		t.Fatalf("unban: %v", err)
	}
}
