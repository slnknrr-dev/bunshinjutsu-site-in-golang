package web

import (
	"net/url"
	"strings"
	"testing"
)

// TestFollowButtons: guests get a sign-in link, nobody follows themselves, the button
// toggles and counts, hidden targets are refused (FEED_RND §2).
func TestFollowButtons(t *testing.T) {
	e := newEnv(t)
	star := e.verified("star")
	fan := e.verified("fan")
	sid := itoa(e.user("star").ID)
	if _, body := e.client().get("/u/star"); !strings.Contains(body, `class="btn sm ghost follow-f" href="/login"`) {
		t.Fatal("guest: no sign-in follow link")
	}
	if _, body := star.get("/u/star"); strings.Contains(body, `name="target" value="u:`+sid+`"`) {
		t.Fatal("a follow button on one's own profile")
	}
	if code, _ := star.post("/follow", url.Values{"target": {"u:" + sid}}); code != 409 {
		t.Fatalf("self follow: %d", code)
	}
	if code, body := fan.post("/follow", url.Values{"target": {"u:" + sid}, "back": {"/u/star"}}); code != 200 || !strings.Contains(body, "Вы подписались") || !strings.Contains(body, "1 подписчик") {
		t.Fatalf("follow: %d", code)
	}
	fan.post("/follow", url.Values{"target": {"u:" + sid}})
	if e.st.Follows(e.user("fan").ID, "u:"+sid) {
		t.Fatal("second press must unfollow")
	}
	ti := e.titleWith("open")
	if _, body := fan.get(titleURL(ti)); !strings.Contains(body, "＋ Отслеживать") {
		t.Fatal("no track button on a setting")
	}
	for _, x := range e.st.People() {
		if code, body := fan.post("/follow", url.Values{"target": {"p:" + x.Slug}, "back": {"/p/" + x.Slug}}); code != 200 || !strings.Contains(body, "✓ Вы подписаны") {
			t.Fatalf("person follow: %d", code)
		}
		break
	}
	star.post("/collections/new", url.Values{"title": {"Тайная"}, "public": {"0"}})
	secret := e.st.Collections(e.user("star").ID)[0]
	for _, target := range []string{"c:" + itoa(secret.ID), "t:99999", "u:0001", "x:1", "p:no-such"} {
		if code, _ := fan.post("/follow", url.Values{"target": {target}}); code != 400 {
			t.Fatalf("target %s: %d", target, code)
		}
	}
	for _, x := range e.st.Titles() {
		if x.Draft {
			if code, _ := fan.post("/follow", url.Values{"target": {"t:" + itoa(x.ID)}}); code != 400 {
				t.Fatalf("draft title: %d", code)
			}
		}
	}
}
