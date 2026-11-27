package web

import (
	"regexp"

	"bunshinjutsu/internal/store"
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

// TestFeed: items from followed members, titles and people; visibility (personal
// collections, hidden reviews, closed sections), dedupe, new episodes and pages (FEED_RND §3).
func TestFeed(t *testing.T) {
	e := newEnv(t)
	star := e.verified("star")
	fan := e.verified("fan")
	starID := e.user("star").ID
	if code, _ := e.client().get("/feed"); code != 200 {
		t.Fatalf("guest feed: %d", code) // redirected to the sign-in page
	}
	if _, body := fan.get("/feed"); !strings.Contains(body, "ещё ни на кого не подписаны") {
		t.Fatal("empty feed hint")
	}
	var ti store.Title
	for _, x := range e.st.Titles() {
		if a, n := x.AiredEpisodes(); !x.Draft && x.Access == 0 && a < n && x.EditPreset == "open" {
			ti = x
			break
		}
	}
	fan.post("/follow", url.Values{"target": {"u:" + itoa(starID)}})
	fan.post("/follow", url.Values{"target": {"t:" + itoa(ti.ID)}})
	person := e.st.People()[0]
	fan.post("/follow", url.Values{"target": {"p:" + person.Slug}})

	star.post(titleURL(ti)+"review", url.Values{"kind": {"review"}, "score": {"8"}, "text": {"Отзыв звезды"}})
	star.post("/collections/new", url.Values{"title": {"Публичная звезды"}, "public": {"1"}})
	star.post("/collections/new", url.Values{"title": {"Личная звезды"}, "public": {"0"}})
	secs := e.st.Sections()
	star.post("/forum/"+itoa(secs[1].ID)+"/new", url.Values{"title": {"Открытая тема звезды"}, "text": {"x"}})
	if _, _, err := e.st.NewTopic(store.Topic{SectionID: secs[4].ID, UserID: starID, Title: "Тема закрытого клуба"}, "x"); err != nil {
		t.Fatal(err)
	}
	// a new episode through an accepted edit
	next := ti
	next.Seasons = append([]store.Season(nil), ti.Seasons...)
	for i := range next.Seasons {
		if next.Seasons[i].Aired < next.Seasons[i].Episodes {
			next.Seasons[i].Aired++
			break
		}
	}
	if _, _, err := e.st.CommitEdit(&next, ti.Version, store.Revision{UserID: starID, Kind: store.RevEdit, Status: store.RevApplied, Before: ti, After: next, Fields: []string{"seasons"}}, ""); err != nil {
		t.Fatal(err)
	}
	// an accepted edit of the person
	p := person
	p.Bio = "Новая биография"
	if _, err := e.st.CommitRef(&p, p.Version, store.RefRev{Entity: store.RefPerson, Key: p.Slug, UserID: starID, Kind: store.RevEdit, Status: store.RevApplied, Summary: "биография"}); err != nil {
		t.Fatal(err)
	}

	_, body := fan.get("/feed")
	for _, want := range []string{"Отзыв звезды", "Публичная звезды", "Открытая тема звезды", "новая серия", "страница обновлена: биография"} {
		if !strings.Contains(body, want) {
			t.Fatalf("feed lacks %q", want)
		}
	}
	for _, bad := range []string{"Личная звезды", "Тема закрытого клуба"} {
		if strings.Contains(body, bad) {
			t.Fatalf("feed shows %q", bad)
		}
	}
	if n := strings.Count(body, "Отзыв звезды"); n != 1 {
		t.Fatalf("the review came %d times (member and title)", n)
	}
	rv, _ := e.st.ReviewOf(starID, ti.ID)
	e.st.SetReviewStatus(rv.ID, store.ReviewHidden, 1, "")
	if _, body := fan.get("/feed"); strings.Contains(body, "Отзыв звезды") {
		t.Fatal("a hidden review stays in the feed")
	}
	for i := 0; i < feedPage+5; i++ {
		e.st.SaveCollection(store.Collection{OwnerID: starID, Title: "Подборка " + itoa(int64(i)), Public: true})
	}
	_, body = fan.get("/feed")
	if strings.Count(body, `class="feed-it`) != feedPage || !strings.Contains(body, "?before=") {
		t.Fatalf("first page: %d items", strings.Count(body, `class="feed-it`))
	}
	m := regexpBefore.FindStringSubmatch(body)
	_, page2 := fan.get("/feed?before=" + m[1])
	if n := strings.Count(page2, `class="feed-it`); n == 0 || n >= feedPage {
		t.Fatalf("second page: %d items", n)
	}
}

var regexpBefore = regexp.MustCompile(`\?before=([^"]+)"`)
