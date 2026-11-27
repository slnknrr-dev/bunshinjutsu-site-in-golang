package web

import (
	"net/url"
	"strings"
	"testing"
)

// TestFirstAccountIsNotAdmin: on an empty base the web form still gives "user" (AUTH_RND §2).
func TestFirstAccountIsNotAdmin(t *testing.T) {
	e := newEnv(t)
	if e.st.UserCount() != 0 {
		t.Fatalf("seed created users: %d", e.st.UserCount())
	}
	first, _ := e.register("first", "first-password")
	if u, _ := e.st.UserByLogin("first"); u.Role != "user" {
		t.Fatalf("first account role = %q", u.Role)
	}
	if code, _ := first.get("/admin/"); code != 403 {
		t.Fatalf("first account reached admin: %d", code)
	}
	if n := e.st.ActiveAdmins(); n != 0 {
		t.Fatalf("active admins = %d", n)
	}
}

// TestAdminDemotesAdmin: with two admins one may demote the other; the demoted one
// loses the panel and its sessions at once (AUTH_RND §2).
func TestAdminDemotesAdmin(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	root := e.admin("root")
	r, _ := e.st.UserByLogin("root")
	if code, _ := boss.post("/admin/users/"+itoa(r.ID), url.Values{"role": {"trusted"}}); code != 200 {
		t.Fatalf("demote: %d", code)
	}
	if u, _ := e.st.UserByLogin("root"); u.Role != "trusted" || len(e.st.SessionsOf(u.ID)) != 0 {
		t.Fatalf("root after demotion: %q, sessions %d", u.Role, len(e.st.SessionsOf(u.ID)))
	}
	if _, body := root.get("/admin/"); strings.Contains(body, "admin-main") || !strings.Contains(body, `action="/login"`) {
		t.Fatal("demoted admin still signed in to the panel")
	}
	if e.st.ActiveAdmins() != 1 {
		t.Fatalf("admins = %d", e.st.ActiveAdmins())
	}
}
