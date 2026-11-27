package web

import (
	"net/url"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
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

// TestQuotesFlow: a quote needs a title, the moment is checked, the text survives a
// refusal, premoderation, the frame and the caption, hiding and the feed (PERSONA_RND §4).
func TestQuotesFlow(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	p := e.st.People()[0]
	page := "/p/" + p.Slug
	c := e.verified("quoter")
	fan := e.verified("fan")
	fan.post("/follow", url.Values{"target": {"p:" + p.Slug}})
	if _, body := c.get(page); !strings.Contains(body, `id="quotes"`) || !strings.Contains(body, `action="/quotes"`) {
		t.Fatal("no quotes block or form")
	}
	code, body := c.post("/quotes", url.Values{"person": {p.Slug}, "text": {"Не всё, что ушло, потеряно"}})
	if code != 422 || !strings.Contains(body, "Выберите сеттинг") || !strings.Contains(body, "Не всё, что ушло, потеряно") {
		t.Fatalf("no title: %d", code)
	}
	var ti store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 && len(x.Seasons) > 0 && x.Seasons[0].Aired >= 2 {
			ti = x
			break
		}
	}
	if code, _ := c.post("/quotes", url.Values{"person": {p.Slug}, "text": {"x"}, "q_title": {itoa(ti.ID)}, "q_s": {"1"}, "q_e": {"2"}, "q_t": {"7:99"}}); code != 422 {
		t.Fatalf("bad time: %d", code)
	}
	if code, body := c.post("/quotes", url.Values{"person": {p.Slug}, "text": {"Не всё, что ушло, потеряно"}, "q_title": {itoa(ti.ID)}, "q_s": {"1"}, "q_e": {"2"}, "q_t": {"7:05"}}); code != 200 || !strings.Contains(body, "на модерацию") {
		t.Fatalf("quote: %d", code)
	}
	q := e.st.PendingQuotes()[0]
	if q.At.T != 425 || q.At.S != 1 || q.At.E != 2 {
		t.Fatalf("stored moment: %+v", q.At)
	}
	if _, body := e.client().get(page); strings.Contains(body, "ушло, потеряно") {
		t.Fatal("a pending quote is public")
	}
	boss.post("/admin/quotes/"+itoa(q.ID), url.Values{"action": {"approve"}})
	_, body = e.client().get(page)
	for _, want := range []string{"Не всё, что ушло, потеряно", ti.Title + ", 1 сезон 2 серия · 7:05", "season-1/episode-2?t=425", "/poster/" + ti.Slug + ".svg?wide=1&amp;f="} {
		if !strings.Contains(body, want) {
			t.Fatalf("published quote lacks %q", want)
		}
	}
	if _, body := fan.get("/feed"); !strings.Contains(body, "цитата: «Не всё, что ушло, потеряно»") {
		t.Fatal("the quote is not in the feed")
	}
	if code, _ := c.post("/admin/quotes/"+itoa(q.ID), url.Values{"action": {"hide"}}); code != 403 {
		t.Fatalf("member hid a quote: %d", code)
	}
	boss.post("/admin/quotes/"+itoa(q.ID), url.Values{"action": {"hide"}, "back": {"1"}})
	if _, body := e.client().get(page); strings.Contains(body, "ушло, потеряно") {
		t.Fatal("a hidden quote is public")
	}
	if code, _ := c.post("/quotes", url.Values{"person": {"no-such"}, "text": {"x"}}); code != 400 {
		t.Fatalf("unknown person: %d", code)
	}
}

// TestQuoteHiddenTitle: a quote goes away with its title when the title turns into a draft (PERSONA_RND §4).
func TestQuoteHiddenTitle(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	p := e.st.People()[0]
	page := "/p/" + p.Slug
	var ti store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 {
			ti = x
			break
		}
	}
	if code, _ := boss.post("/quotes", url.Values{"person": {p.Slug}, "text": {"Тишина тоже реплика"}, "q_title": {itoa(ti.ID)}}); code != 200 {
		t.Fatalf("quote: %d", code)
	}
	if _, body := e.client().get(page); !strings.Contains(body, "Тишина тоже реплика") {
		t.Fatal("a staff quote is not public")
	}
	ti.Draft = true
	if _, err := e.st.PutTitle(ti); err != nil {
		t.Fatal(err)
	}
	if _, body := e.client().get(page); strings.Contains(body, "Тишина тоже реплика") {
		t.Fatal("a quote from a draft title is public")
	}
	if _, body := boss.get(page); !strings.Contains(body, "Тишина тоже реплика") {
		t.Fatal("staff lost a quote from a draft title")
	}
}

// TestStudioLanding: eras by year and the best-rated works, screens with frames,
// a version switch, an unknown version falls back, an empty studio has the intro only (PERSONA_RND §5).
func TestStudioLanding(t *testing.T) {
	e := newEnv(t)
	var st store.Studio
	works := 0
	for _, x := range e.st.Studios() {
		_, body := e.client().get("/studio/" + x.Slug)
		if n := strings.Count(body, `class="ld-screen`); n > works {
			st, works = x, n
		}
	}
	_, body := e.client().get("/studio/" + st.Slug)
	if works < 3 || !strings.Contains(body, "?v=era-1#scr-0") || !strings.Contains(body, `class="on"`) || !strings.Contains(body, "Ранние годы") || !strings.Contains(body, "Эпоха «") {
		t.Fatalf("versions: %d screens", works)
	}
	if !strings.Contains(body, "url(&#39;/poster/") && !strings.Contains(body, "url('/poster/") {
		t.Fatal("no frame behind the screens")
	}
	if !strings.Contains(body, `id="works"`) || !strings.Contains(body, `id="posts"`) {
		t.Fatal("works or posts below the landing")
	}
	i := strings.Index(body, "?v=work-")
	slug := body[i+len("?v=work-") : i+strings.Index(body[i:], "#")]
	_, wb := e.client().get("/studio/" + st.Slug + "?v=work-" + slug)
	if !strings.Contains(wb, "Как это снято") || !strings.Contains(wb, "Что осталось после") || strings.Count(wb, `class="ld-screen`) != 4 {
		t.Fatal("a key work version")
	}
	if _, xb := e.client().get("/studio/" + st.Slug + "?v=nonsense"); !strings.Contains(xb, "Ранние годы</a>") || strings.Count(xb, `class="ld-screen`) != works {
		t.Fatal("an unknown version must fall back to the first era")
	}
	if err := e.st.PutStudio(store.Studio{Slug: "empty-studio", Name: "Пустая студия", Kind: st.Kind}); err != nil {
		t.Fatal(err)
	}
	if code, eb := e.client().get("/studio/empty-studio"); code != 200 || strings.Count(eb, `class="ld-screen`) != 1 || strings.Contains(eb, "ld-versions") {
		t.Fatalf("empty studio: %d", code)
	}
}
