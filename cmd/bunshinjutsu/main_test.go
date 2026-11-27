package main

import (
	"strings"
	"testing"
	"time"

	"bunshinjutsu/internal/auth"
	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/store"
)

func withBase(t *testing.T, root string, f func(st *store.Store)) {
	t.Helper()
	st, err := store.Open(config.Config{Root: root}.DBDir(), store.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	f(st)
}

// TestUserCommands: user add / user role are how a site gets its administrator (AUTH_RND §2).
func TestUserCommands(t *testing.T) {
	auth.Iterations = 1000
	root := t.TempDir()

	// the owner registered on the site first: an ordinary account with a session
	var ownerID int64
	withBase(t, root, func(st *store.Store) {
		u, err := st.CreateUser(store.User{Login: "owner", Email: "owner@example.org", Role: "user"})
		if err != nil {
			t.Fatal(err)
		}
		ownerID = u.ID
		st.PutSession(store.Session{Hash: "h1", UserID: u.ID, Expires: time.Now().Add(time.Hour)})
	})

	if err := userRole([]string{"-r", root, "-login", "nobody", "-role", "admin"}); err == nil {
		t.Fatal("unknown login accepted")
	}
	if err := userRole([]string{"-r", root, "-login", "owner", "-role", "guest"}); err == nil {
		t.Fatal("role guest accepted")
	}
	if err := userRole([]string{"-r", root, "-login", "owner", "-role", "admin"}); err != nil {
		t.Fatal(err)
	}
	withBase(t, root, func(st *store.Store) {
		if u, _ := st.UserByID(ownerID); u.Role != "admin" || st.ActiveAdmins() != 1 {
			t.Fatalf("owner role = %q, admins = %d", u.Role, st.ActiveAdmins())
		}
		if len(st.SessionsOf(ownerID)) != 1 {
			t.Fatal("promotion ended the session")
		}
	})

	if err := userAdd([]string{"-r", root, "-login", "second", "-email", "second@example.org"}); err != nil {
		t.Fatal(err)
	}
	// a downgrade ends the sessions; the command line may leave the site without admins
	if err := userRole([]string{"-r", root, "-login", "owner", "-role", "trusted"}); err != nil {
		t.Fatal(err)
	}
	withBase(t, root, func(st *store.Store) {
		if len(st.SessionsOf(ownerID)) != 0 {
			t.Fatal("downgrade kept the session")
		}
		if u, _ := st.UserByLogin("second"); u.Role != "admin" || !u.Verified || st.ActiveAdmins() != 1 {
			t.Fatalf("second = %+v, admins = %d", u, st.ActiveAdmins())
		}
	})

	// a running serve holds the base: the command refuses instead of writing alongside it
	withBase(t, root, func(*store.Store) {
		err := userRole([]string{"-r", root, "-login", "owner", "-role", "admin"})
		if err == nil || !strings.Contains(err.Error(), "занята") {
			t.Fatalf("locked base: %v", err)
		}
	})
}
