package web

import (
	"net/url"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

func TestRefModeration(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	p := e.st.People()[0]

	pendingID := func() int64 {
		ps := e.st.PendingRefRevs()
		return ps[len(ps)-1].ID
	}
	act := func(id int64, action string) (int, string) {
		return boss.post("/admin/refrevs/"+itoa(id), url.Values{"action": {action}, "note": {"спасибо"}})
	}

	// a suggestion is listed and approved on top of a later staff edit (merge)
	f := personForm(p)
	f.Set("bio", "Биография от участника")
	sakura.post("/p/"+p.Slug+"/edit", f)
	bioRev := pendingID()
	if _, body := boss.get("/admin/moderation"); !strings.Contains(body, "Правки справочника") || !strings.Contains(body, "Биография от участника") {
		t.Fatal("suggestion is not in the moderation queue")
	}
	if code, _ := sakura.post("/admin/refrevs/"+itoa(bioRev), url.Values{"action": {"approve"}}); code != 403 {
		t.Fatalf("non-staff approve: %d", code)
	}
	f2 := personForm(p)
	f2.Set("country", "Тайвань")
	boss.post("/p/"+p.Slug+"/edit", f2)
	act(bioRev, "approve")
	if got := e.person(p.Slug); got.Bio != "Биография от участника" || got.Country != "Тайвань" || got.Version != 2 {
		t.Fatalf("approve with merge: %+v", got)
	}
	if r, _ := e.st.RefRevByID(bioRev); r.Status != store.RevApplied || r.ModNote != "спасибо" {
		t.Fatalf("approved revision: %+v", r)
	}

	// a suggestion on a field changed since → conflict, nothing applied; then rejected
	f3 := personForm(e.person(p.Slug)) // a stale form would already conflict on submit (409)
	f3.Set("country", "Китай")
	sakura.post("/p/"+p.Slug+"/edit", f3)
	f4 := personForm(e.person(p.Slug))
	f4.Set("country", "Тайвань (Китайская Республика)")
	boss.post("/p/"+p.Slug+"/edit", f4)
	if code, body := act(pendingID(), "approve"); code != 200 || !strings.Contains(body, "нельзя принять автоматически") {
		t.Fatalf("conflict: %d", code)
	}
	if e.person(p.Slug).Country != "Тайвань (Китайская Республика)" {
		t.Fatal("conflicting suggestion overwrote the staff edit")
	}
	id := pendingID()
	act(id, "reject")
	if r, _ := e.st.RefRevByID(id); r.Status != store.RevRejected {
		t.Fatalf("reject: %s", r.Status)
	}
	if code, _ := act(id, "approve"); code != 404 {
		t.Fatalf("approving a rejected revision: %d", code)
	}

	// a new person through moderation; a taken slug at approval time is reported
	sakura.post("/p/new", url.Values{"name": {"Новичок"}, "orig": {"Novice"}, "roles": {store.RoleActor}})
	create := pendingID()
	act(create, "approve")
	if got := e.person("novice"); got.Name != "Новичок" || got.Version != 1 {
		t.Fatalf("approved create: %+v", got)
	}
	sakura.post("/p/new", url.Values{"name": {"Новичок"}, "orig": {"Novice"}, "roles": {store.RoleActor}}) // slug novice-2
	boss.post("/p/new", url.Values{"name": {"Другой"}, "orig": {"Novice 2"}, "roles": {store.RoleActor}})  // takes novice-2 first
	if code, body := act(pendingID(), "approve"); code != 200 || !strings.Contains(body, "такая уже есть") {
		t.Fatalf("slug taken before approval: %d", code)
	}
}
