package web

import (
	"net/url"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

func (e *env) setRole(login, role string) {
	e.t.Helper()
	u, _ := e.st.UserByLogin(login)
	u.Role = role
	if err := e.st.PutUser(u); err != nil {
		e.t.Fatal(err)
	}
}

func TestLeadsAndUndoRight(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password") // first account = admin
	kenji := e.verified("kenji")
	sakura := e.verified("sakura")
	ti := e.titleWith("open")
	other := e.titleWith("community")

	// a verified user has no maintain right
	if code, _ := sakura.post(titleURL(ti)+"lead", url.Values{}); code != 403 {
		t.Fatalf("verified user applied: %d", code)
	}
	if _, body := sakura.get(titleURL(ti)); strings.Contains(body, "Стать ведущим") {
		t.Fatal("apply button shown without the right")
	}

	e.setRole("kenji", "trusted")
	if _, body := kenji.get(titleURL(ti)); !strings.Contains(body, "Стать ведущим") {
		t.Fatal("no apply button for a trusted user")
	}
	kenji.post(titleURL(ti)+"lead", url.Values{"note": {"Слежу за сериалом с первой серии"}})
	kenji.post(titleURL(ti)+"lead", url.Values{}) // a repeat is a no-op
	kenji.post(titleURL(other)+"lead", url.Values{})
	if n := len(e.st.PendingLeads()); n != 2 {
		t.Fatalf("pending leads: %d", n)
	}
	if _, body := kenji.get(titleURL(ti)); !strings.Contains(body, "ждёт проверки") {
		t.Fatal("pending state not shown")
	}

	// an applied edit by someone else, to be undone later
	f := form(ti)
	f.Set("director", "Чужой режиссёр")
	boss.post(titleURL(ti)+"edit", f)
	rev := e.st.RevisionsOf(ti.ID)[0]
	undo := titleURL(ti) + "history/" + itoa(rev.ID) + "/undo"

	// not a maintainer yet: trusted alone is not enough
	if code, _ := kenji.post(undo, url.Values{}); code != 403 {
		t.Fatalf("applicant undid an edit: %d", code)
	}

	// staff sees the queue and approves one, rejects the other
	if _, body := boss.get("/admin/moderation"); !strings.Contains(body, "Слежу за сериалом") {
		t.Fatal("application is not in the queue")
	}
	if code, _ := sakura.post("/admin/leads/1", url.Values{"action": {"approve"}}); code != 403 {
		t.Fatalf("non-staff approved: %d", code)
	}
	for _, l := range e.st.PendingLeads() {
		action := "reject"
		if l.TitleID == ti.ID {
			action = "approve"
		}
		boss.post("/admin/leads/"+itoa(l.ID), url.Values{"action": {action}})
	}
	if !e.st.IsLead(ti.ID, idOf(e, "kenji")) || e.st.IsLead(other.ID, idOf(e, "kenji")) {
		t.Fatal("approve / reject did not apply")
	}
	if _, body := e.client().get(titleURL(ti)); !strings.Contains(body, `href="/u/kenji"`) {
		t.Fatal("maintainer is not listed on the setting page")
	}

	// the maintainer can undo here, but not on another setting
	if _, body := kenji.get(titleURL(ti) + "history"); !strings.Contains(body, "/undo") {
		t.Fatal("undo button missing for the maintainer")
	}
	if code, _ := kenji.post(undo, url.Values{}); code != 200 {
		t.Fatalf("maintainer undo: %d", code)
	}
	if got := e.title(ti.ID); got.Director != ti.Director {
		t.Fatalf("undo did not revert: %q", got.Director)
	}
	f = form(other)
	f.Set("director", "Ещё один")
	boss.post(titleURL(other)+"edit", f)
	r2 := e.st.RevisionsOf(other.ID)[0]
	if code, _ := kenji.post(titleURL(other)+"history/"+itoa(r2.ID)+"/undo", url.Values{}); code != 403 {
		t.Fatalf("maintainer undid an edit of another setting: %d", code)
	}

	// a rejected user may apply again; demoting removes the right without touching the record
	kenji.post(titleURL(other)+"lead", url.Values{})
	if _, ok := e.st.LeadOf(other.ID, idOf(e, "kenji")); !ok {
		t.Fatal("re-application after rejection failed")
	}
	e.setRole("kenji", "verified")
	if code, _ := kenji.post(undo, url.Values{}); code != 403 {
		t.Fatalf("demoted maintainer kept the undo right: %d", code)
	}
	l, _ := e.st.LeadOf(other.ID, idOf(e, "kenji"))
	if _, body := boss.post("/admin/leads/"+itoa(l.ID), url.Values{"action": {"approve"}}); !strings.Contains(body, "больше нет права") {
		t.Fatal("approved an application of a user without the right")
	}

	// stepping down and staff removal
	e.setRole("kenji", "trusted")
	kenji.post(titleURL(ti)+"lead/leave", url.Values{})
	if e.st.IsLead(ti.ID, idOf(e, "kenji")) {
		t.Fatal("step down did not work")
	}
	boss.post("/admin/leads/"+itoa(l.ID), url.Values{"action": {"approve"}})
	if !e.st.IsLead(other.ID, idOf(e, "kenji")) {
		t.Fatal("second approve failed")
	}
	boss.post("/admin/leads/"+itoa(l.ID), url.Values{"action": {"remove"}})
	if got, _ := e.st.LeadByID(l.ID); got.Status != store.LeadLeft {
		t.Fatalf("remove: %s", got.Status)
	}
}

func idOf(e *env, login string) int64 {
	u, _ := e.st.UserByLogin(login)
	return u.ID
}
