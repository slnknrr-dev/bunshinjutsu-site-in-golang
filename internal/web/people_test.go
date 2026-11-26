package web

import (
	"html"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

func TestPeoplePages(t *testing.T) {
	e := newEnv(t)
	c := e.client()

	// a public title with characters and dubs
	var ti store.Title
	for _, x := range e.st.Titles() {
		if x.Access == 0 && len(e.st.Dubs(x.ID)) > 0 && len(e.st.CharactersOf(x.ID)) > 0 {
			ti = x
			break
		}
	}
	cr := e.st.CreditsOf(ti.ID)
	dir, _ := e.st.Person(cr.Director)
	ch := e.st.CharactersOf(ti.ID)[0]
	dub := e.st.Dubs(ti.ID)[0]
	studio, _ := e.st.Studio(dub.Studio)
	voice, _ := e.st.Person(dub.Cast[0].Person)

	code, body := c.get(titleURL(ti))
	body = html.UnescapeString(body)
	for _, want := range []string{"Создатели и голоса", "/p/" + dir.Slug + "?role=director", "/c/" + ch.Slug, "/studio/" + studio.Slug, voice.Name} {
		if code != 200 || !strings.Contains(body, want) {
			t.Fatalf("setting page lacks %q (%d)", want, code)
		}
	}

	code, body = c.get("/p/" + dir.Slug + "?role=director")
	if code != 200 || !strings.Contains(body, dir.Name) || !strings.Contains(html.UnescapeString(body), ti.Title) {
		t.Fatalf("person page: %d", code)
	}
	if _, body = c.get("/p/" + voice.Slug + "?role=dubber"); !strings.Contains(html.UnescapeString(body), studio.Name) {
		t.Fatal("dubber page does not show the dub studio")
	}
	code, body = c.get("/c/" + ch.Slug)
	if code != 200 || !strings.Contains(body, "Голоса") || !strings.Contains(html.UnescapeString(body), ti.Title) {
		t.Fatalf("character page: %d", code)
	}
	code, body = c.get("/studio/" + studio.Slug)
	if code != 200 || !strings.Contains(body, "Голоса студии") || !strings.Contains(body, "/p/"+voice.Slug) {
		t.Fatalf("studio page: %d", code)
	}
	for _, p := range []string{"/p/nobody", "/c/nobody", "/studio/nobody", "/img/person/nobody.svg", "/img/x/" + dir.Slug + ".svg"} {
		if code, _ := c.get(p); code != 404 {
			t.Fatalf("%s: %d", p, code)
		}
	}
	for _, p := range []string{"/img/person/" + dir.Slug + ".svg", "/img/char/" + ch.Slug + ".svg", "/img/studio/" + studio.Slug + ".svg"} {
		if code, body := c.get(p); code != 200 || !strings.HasPrefix(body, "<svg") {
			t.Fatalf("%s: %d", p, code)
		}
	}
}

func TestPeopleHideDrafts(t *testing.T) {
	e := newEnv(t)
	var draft store.Title
	for _, x := range e.st.Titles() {
		if len(e.st.CharactersOf(x.ID)) > 0 {
			draft = x
			break
		}
	}
	draft.Draft = true
	if _, err := e.st.PutTitle(draft); err != nil {
		t.Fatal(err)
	}
	ch := e.st.CharactersOf(draft.ID)[0]
	c := e.client()
	if code, _ := c.get("/c/" + ch.Slug); code != 404 {
		t.Fatalf("character of a draft is visible to a guest: %d", code)
	}
	dir := e.st.CreditsOf(draft.ID).Director
	if _, body := c.get("/p/" + dir + "?role=director"); strings.Contains(body, titleURL(draft)) {
		t.Fatal("filmography lists a draft")
	}
	boss, _ := e.register("boss", "boss-password")
	if code, _ := boss.get("/c/" + ch.Slug); code != 200 {
		t.Fatalf("staff does not see the draft's character: %d", code)
	}
}
