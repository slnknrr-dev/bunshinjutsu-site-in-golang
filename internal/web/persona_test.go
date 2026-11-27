package web

import (
	"net/url"
	"strings"
	"testing"
)

// TestPagePostsFlow: rights and premoderation, references, queries and moments,
// a refused form keeps the text, likes, hiding, staff posts and the feed (PERSONA_RND §2–§3).
func TestPagePostsFlow(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	people := e.st.People()
	p, other := people[0], people[1]
	page := "/p/" + p.Slug
	owner := "p:" + p.Slug
	if _, body := e.client().get(page); !strings.Contains(body, `id="posts"`) || strings.Contains(body, `action="/pposts"`) {
		t.Fatal("guest: no posts block or a composer")
	}
	fresh, _ := e.register("fresh", "fresh-password")
	if code, _ := fresh.post("/pposts", url.Values{"owner": {owner}, "kind": {"thought"}, "text": {"x"}}); code != 403 {
		t.Fatalf("unconfirmed member posted: %d", code)
	}
	c := e.verified("writer")
	fan := e.verified("fan")
	fan.post("/follow", url.Values{"target": {owner}})

	code, body := c.post("/pposts", url.Values{"owner": {owner}, "kind": {"ref"}, "reftype": {"person"}, "ref": {"Нет такого человека"}, "text": {"Отсылка к никому"}})
	if code != 422 || !strings.Contains(body, "не нашли такую запись") || !strings.Contains(body, "Отсылка к никому") {
		t.Fatalf("bad reference: %d", code)
	}
	ti := e.titleWith("open")
	if code, _ := c.post("/pposts", url.Values{"owner": {owner}, "kind": {"thought"}, "text": {"x"}, "il_title": {itoa(ti.ID)}, "il_s": {"1"}, "il_e": {"999"}}); code != 422 {
		t.Fatalf("an episode that has not aired: %d", code)
	}
	code, body = c.post("/pposts", url.Values{"owner": {owner}, "kind": {"ref"}, "reftype": {"person"}, "ref": {other.Name}, "text": {"Оба <b>работали</b> с тишиной"},
		"il_title": {itoa(ti.ID)}, "il_s": {"1"}, "il_e": {"1"}, "il_t": {"12:40"}})
	if code != 200 || !strings.Contains(body, "на модерацию") {
		t.Fatalf("post: %d", code)
	}
	if _, body := e.client().get(page); strings.Contains(body, "работали") {
		t.Fatal("a pending post is public")
	}
	posts := e.st.PendingPagePosts()
	if len(posts) != 1 || posts[0].Ref != "person:"+other.Slug || posts[0].Illus.T != 760 {
		t.Fatalf("stored post: %+v", posts)
	}
	if _, body := boss.get("/admin/moderation"); !strings.Contains(body, "работали") {
		t.Fatal("not in the moderation queue")
	}
	boss.post("/admin/pposts/"+itoa(posts[0].ID), url.Values{"action": {"approve"}})
	_, body = e.client().get(page)
	for _, want := range []string{"Оба &lt;b&gt;работали", `href="/p/` + other.Slug + `"`, "/poster/" + ti.Slug + ".svg?wide=1&amp;f=", "1 сезон 1 серия · 12:40", "добавил(а) <a href=\"/u/writer\">"} {
		if !strings.Contains(body, want) {
			t.Fatalf("published post lacks %q", want)
		}
	}
	if n := e.st.Notifications(e.user("writer").ID); len(n) == 0 || !strings.Contains(n[0].Text, "принято") {
		t.Fatal("the author was not told about the decision")
	}
	if _, body := fan.get("/feed"); !strings.Contains(body, "Отсылка: Оба") {
		t.Fatal("the post is not in the follower's feed")
	}

	id := itoa(posts[0].ID)
	if code, _ := c.post("/pposts/"+id+"/like", url.Values{}); code != 409 {
		t.Fatalf("own like: %d", code)
	}
	fan.post("/pposts/"+id+"/like", url.Values{})
	if x, _ := e.st.PagePostByID(posts[0].ID); len(x.Likes) != 1 {
		t.Fatalf("likes = %v", x.Likes)
	}
	if code, _ := fan.post("/admin/pposts/"+id, url.Values{"action": {"hide"}}); code != 403 {
		t.Fatalf("member hid a post: %d", code)
	}

	// a query post by staff on a studio page: published at once
	st := e.st.Studios()[0]
	boss.post("/pposts", url.Values{"owner": {"s:" + st.Slug}, "kind": {"query"}, "query": {`жанр:"драма"`}, "text": {"Всё драматичное студии"}})
	_, body = e.client().get("/studio/" + st.Slug)
	if !strings.Contains(body, "Всё драматичное студии") || !strings.Contains(body, "/search?q=%d0%b6%d0%b0%d0%bd%d1%80%3a%22") {
		t.Fatal("studio query post")
	}
	boss.post("/admin/pposts/"+id, url.Values{"action": {"hide"}, "back": {"1"}})
	if _, body := e.client().get(page); strings.Contains(body, "работали") {
		t.Fatal("a hidden post is public")
	}
	if code, _ := c.post("/pposts", url.Values{"owner": {"p:no-such"}, "kind": {"text"}, "text": {"x"}}); code != 400 {
		t.Fatalf("unknown page: %d", code)
	}
}

// TestSearchLinksEncodedOnce: html/template encodes query values itself; a value
// encoded before it arrived as %25D0… and searched for the percent codes.
func TestSearchLinksEncodedOnce(t *testing.T) {
	e := newEnv(t)
	st := e.st.Studios()[0]
	_, body := e.client().get("/studio/" + st.Slug)
	if strings.Contains(body, "%25") || !strings.Contains(body, `/search?q=%d1%81%d1%82%d1%83%d0%b4%d0%b8%d1%8f%3a%22`) {
		t.Fatal("the studio search link is not encoded exactly once")
	}
	p := e.st.People()[0]
	if _, body := e.client().get("/p/" + p.Slug); strings.Contains(body, "/search?q=%25") {
		t.Fatal("a person search link is encoded twice")
	}
	c := e.st.Characters()[0]
	if _, body := e.client().get("/c/" + c.Slug); strings.Contains(body, "/search?q=%25") || !strings.Contains(body, "/search?q=%d0%bf%d0%b5%d1%80%d1%81%d0%be%d0%bd%d0%b0%d0%b6") {
		t.Fatal("the character search link")
	}
}
