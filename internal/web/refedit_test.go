package web

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

// personForm is what the browser submits for a person.
func personForm(p store.Person) url.Values {
	f := url.Values{"version": {strconv.Itoa(p.Version)}, "name": {p.Name}, "orig": {p.Orig}, "country": {p.Country}, "bio": {p.Bio}, "roles": p.Roles}
	if p.Born != 0 {
		f.Set("born", strconv.Itoa(p.Born))
	}
	return f
}

func (e *env) person(slug string) store.Person {
	p, _ := e.st.Person(slug)
	return p
}

func TestRefEditPerson(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	guest := e.client()
	p := e.st.People()[0]

	if code, _ := guest.get("/p/" + p.Slug + "/edit"); code != 200 { // redirected to the sign-in page
		t.Fatalf("guest edit form: %d", code)
	}
	if code, _ := guest.post("/p/"+p.Slug+"/edit", personForm(p)); code != 403 {
		t.Fatalf("guest edit: %d", code)
	}

	// a verified member suggests: nothing changes until moderation
	f := personForm(p)
	f.Set("bio", "Новая биография")
	if code, body := sakura.post("/p/"+p.Slug+"/edit", f); code != 200 || !strings.Contains(body, "на премодерацию") {
		t.Fatalf("suggest: %d", code)
	}
	if e.person(p.Slug).Bio == "Новая биография" || len(e.st.PendingRefRevs()) != 1 {
		t.Fatal("a suggestion was applied directly")
	}

	// staff edits directly; a stale form on another field merges, on the same field conflicts
	f = personForm(p)
	f.Set("country", "Корея")
	boss.post("/p/"+p.Slug+"/edit", f)
	if got := e.person(p.Slug); got.Country != "Корея" || got.Version != 1 {
		t.Fatalf("staff edit: %+v", got)
	}
	stale := personForm(p) // version 0
	stale.Set("born", "1970")
	boss.post("/p/"+p.Slug+"/edit", stale)
	if got := e.person(p.Slug); got.Born != 1970 || got.Country != "Корея" || got.Version != 2 {
		t.Fatalf("merge: %+v", got)
	}
	stale.Set("country", "Япония")
	if code, body := boss.post("/p/"+p.Slug+"/edit", stale); code != 409 || !strings.Contains(body, "Страна") {
		t.Fatalf("conflict: %d", code)
	}

	// validation
	bad := personForm(e.person(p.Slug))
	bad.Del("roles")
	bad.Set("born", "1700")
	if code, body := boss.post("/p/"+p.Slug+"/edit", bad); code != 422 || !strings.Contains(body, "хотя бы одну роль") || !strings.Contains(body, "Год рождения") {
		t.Fatalf("validation: %d", code)
	}

	// history and undo: staff only
	_, body := guest.get("/p/" + p.Slug + "/history")
	if !strings.Contains(body, "Корея") || strings.Contains(body, "Новая биография") {
		t.Fatal("history must show applied edits only to a guest")
	}
	revs := e.st.RefRevsOf(store.RefPerson, p.Slug) // newest first: born, country, (pending bio)
	var countryRev store.RefRev
	for _, r := range revs {
		if r.Status == store.RevApplied && len(r.Fields) == 1 && r.Fields[0] == "country" {
			countryRev = r
		}
	}
	undo := "/p/" + p.Slug + "/history/" + itoa(countryRev.ID) + "/undo"
	if code, _ := sakura.post(undo, url.Values{}); code != 403 {
		t.Fatalf("verified undo: %d", code)
	}
	boss.post(undo, url.Values{})
	if got := e.person(p.Slug); got.Country != p.Country || got.Born != 1970 {
		t.Fatalf("undo: %+v", got)
	}

	// create: staff directly, a verified member through moderation
	nf := url.Values{"name": {"Хана Ли"}, "orig": {"Hana Lee"}, "roles": {store.RoleActor, store.RoleDubber}}
	boss.post("/p/new", nf)
	if got := e.person("hana-lee"); got.Name != "Хана Ли" || got.Version != 1 {
		t.Fatalf("create: %+v", got)
	}
	if code, body := guest.get("/p/hana-lee"); code != 200 || !strings.Contains(body, "Хана Ли") {
		t.Fatalf("new person page: %d", code)
	}
	boss.post("/p/new", nf) // same name: a free slug is picked
	if e.person("hana-lee-2").Name != "Хана Ли" {
		t.Fatal("second person with the same name")
	}
	sakura.post("/p/new", url.Values{"name": {"Новичок"}, "roles": {store.RoleActor}})
	if e.st.RefExists(store.RefPerson, "novichok") {
		t.Fatal("a verified member created a person without moderation")
	}
}

func TestRefEditTitleBound(t *testing.T) {
	e := newEnv(t)
	boss, _ := e.register("boss", "boss-password")
	sakura := e.verified("sakura")
	kenji := e.verified("kenji")
	e.setRole("kenji", "trusted")

	staffOnly := e.titleWith("staff")
	ch := e.st.CharactersOf(staffOnly.ID)[0]
	if code, _ := sakura.post("/c/"+ch.Slug+"/edit", url.Values{"version": {"0"}, "name": {"X"}}); code != 403 {
		t.Fatalf("character of a staff-only setting: %d", code)
	}

	// credits: names resolve to people; an unknown name is an error
	ti := e.titleWith("open")
	other := e.st.People()[1]
	cr := e.st.CreditsOf(ti.ID)
	f := url.Values{"version": {"0"}, "studio": {cr.Studio}}
	for _, rl := range store.MakerRoles {
		f.Set("m_"+rl, e.person(cr.ByRole(rl)).Name)
	}
	f.Set("m_director", other.Name)
	f.Set("m_writer", "Никто Никтович")
	if code, body := boss.post(titleURL(ti)+"credits/edit", f); code != 422 || !strings.Contains(body, "Никто Никтович") {
		t.Fatalf("unknown person: %d", code)
	}
	f.Set("m_writer", "")
	boss.post(titleURL(ti)+"credits/edit", f)
	if got := e.st.CreditsOf(ti.ID); got.Director != other.Slug || got.Writer != "" {
		t.Fatalf("credits: %+v", got)
	}
	if _, body := e.client().get(titleURL(ti)); !strings.Contains(body, "/p/"+other.Slug+"?role=director") {
		t.Fatal("setting page does not show the new director")
	}

	// a character and a dub created by staff
	boss.post(titleURL(ti)+"characters/new", url.Values{"name": {"Мина"}, "original": {other.Name}})
	mina := "mina-" + strconv.FormatInt(ti.ID, 10)
	if c, ok := e.st.Character(mina); !ok || c.Original != other.Slug || c.TitleID != ti.ID {
		t.Fatalf("character create: %+v", c)
	}
	var dubStudio string
	for _, st := range e.st.Studios() {
		if st.Kind == store.StudioDub {
			dubStudio = st.Slug
		}
	}
	before := len(e.st.Dubs(ti.ID))
	boss.post(titleURL(ti)+"dubs/new", url.Values{"studio": {dubStudio}, "kind": {"dub"}, "v_" + mina: {other.Name}})
	dubs := e.st.Dubs(ti.ID)
	if len(dubs) != before+1 || dubs[len(dubs)-1].Cast[0].Character != mina {
		t.Fatalf("dub create: %d → %d", before, len(dubs))
	}

	// undo on a title-bound entity: the setting's lead may, a trusted non-lead may not
	credRev := e.st.RefRevsOf(store.RefCredits, strconv.FormatInt(ti.ID, 10))[0]
	undo := titleURL(ti) + "credits/history/" + itoa(credRev.ID) + "/undo"
	if code, _ := kenji.post(undo, url.Values{}); code != 403 {
		t.Fatalf("non-lead undo: %d", code)
	}
	l, _ := e.st.ApplyLead(store.Lead{TitleID: ti.ID, UserID: idOf(e, "kenji")})
	e.st.SetLeadStatus(l.ID, store.LeadActive, idOf(e, "boss"), "")
	if code, _ := kenji.post(undo, url.Values{}); code != 200 {
		t.Fatalf("lead undo: %d", code)
	}
	if got := e.st.CreditsOf(ti.ID); got.Director != cr.Director || got.Writer != cr.Writer {
		t.Fatalf("credits after undo: %+v", got)
	}

	// a draft's characters are hidden from strangers
	draft := ti
	draft.Draft = true
	e.st.PutTitle(draft)
	if code, _ := sakura.get("/c/" + mina + "/edit"); code != 404 {
		t.Fatalf("character of a draft: %d", code)
	}
}
