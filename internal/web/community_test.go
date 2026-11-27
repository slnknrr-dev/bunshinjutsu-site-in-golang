package web

import (
	"net/url"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

// TestVotes: guests see read-only stars; a member scores, changes, takes back the score
// and likes; a locked title refuses; the rating on the page moves (COMMUNITY_RND §2).
func TestVotes(t *testing.T) {
	e := newEnv(t)
	ti := e.titleWith("community")
	page := titleURL(ti)
	if _, body := e.client().get(page); strings.Contains(body, `action="`+page+`vote"`) || !strings.Contains(body, `class="stars"`) {
		t.Fatal("guest got the vote form or no stars")
	}
	if code, _ := e.client().post(page+"vote", url.Values{"score": {"5"}}); code != 403 {
		t.Fatalf("guest vote: %d", code)
	}
	c := e.verified("rater")
	if _, body := c.get(page); !strings.Contains(body, `action="`+page+`vote"`) {
		t.Fatal("member has no vote form")
	}
	before, _ := e.st.TitleByID(ti.ID)
	if code, body := c.post(page+"vote", url.Values{"score": {"1"}, "back": {page + "?layout=alt"}}); code != 200 || !strings.Contains(body, "Голос учтён") {
		t.Fatalf("vote: %d", code)
	}
	after, _ := e.st.TitleByID(ti.ID)
	if after.Ratings.Site >= before.Ratings.Site || e.st.LiveVotes(ti.ID) != 1 {
		t.Fatalf("rating %.2f → %.2f, live %d", before.Ratings.Site, after.Ratings.Site, e.st.LiveVotes(ti.ID))
	}
	if _, body := c.get(page); !strings.Contains(body, "ваша оценка: 1") {
		t.Fatal("own score not shown")
	}
	c.post(page+"vote", url.Values{"score": {"1"}}) // the same score again takes it back
	if v, _ := e.st.VoteOf(e.user("rater").ID, ti.ID); v.Score != 0 || e.st.LiveVotes(ti.ID) != 0 {
		t.Fatalf("score not taken back: %+v", v)
	}
	c.post(page+"vote", url.Values{"like": {"1"}})
	if v, _ := e.st.VoteOf(e.user("rater").ID, ti.ID); v.Like != 1 {
		t.Fatalf("like: %+v", v)
	}
	if got, _ := e.st.TitleByID(ti.ID); got.Votes.Up != before.Votes.Up+1 {
		t.Fatalf("up %d → %d", before.Votes.Up, got.Votes.Up)
	}
	if code, _ := c.post(page+"vote", url.Values{"score": {"11"}}); code != 400 {
		t.Fatalf("score 11: %d", code)
	}
	for _, x := range e.st.Titles() {
		if x.Access > 1 && !x.Draft {
			if code, _ := c.post(titleURL(x)+"vote", url.Values{"score": {"7"}}); code != 403 {
				t.Fatalf("locked title vote: %d", code)
			}
			return
		}
	}
	t.Fatal("no locked title in the seed")
}

func (e *env) user(login string) store.User {
	e.t.Helper()
	u, ok := e.st.UserByLogin(login)
	if !ok {
		e.t.Fatalf("no user %s", login)
	}
	return u
}

// TestReviewFlow: premoderation by kind and e-mail status, the critique length with
// the text kept on refusal, moderation, helpful marks and hiding (COMMUNITY_RND §3).
func TestReviewFlow(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	ti := e.titleWith("community")
	page := titleURL(ti)
	if _, body := e.client().get(page); !strings.Contains(body, `id="reviews"`) || strings.Contains(body, `action="`+page+`review"`) {
		t.Fatal("guest: no reviews block or a review form")
	}

	fresh, _ := e.register("fresh", "fresh-password") // e-mail not confirmed
	if code, body := fresh.post(page+"review", url.Values{"kind": {"review"}, "score": {"6"}, "text": {"Неплохо"}}); code != 200 || !strings.Contains(body, "на модерацию") {
		t.Fatalf("unconfirmed review: %d", code)
	}
	if code, _ := fresh.post(page+"review", url.Values{"kind": {"critique"}, "score": {"6"}, "text": {strings.Repeat("я", 1600)}}); code != 403 {
		t.Fatalf("unconfirmed critique: %d", code)
	}

	c := e.verified("critic")
	if code, body := c.post(page+"review", url.Values{"kind": {"review"}, "score": {"8"}, "text": {"Смотрела <b>на одном</b> дыхании"}}); code != 200 || !strings.Contains(body, "Отзыв опубликован") || !strings.Contains(body, "&lt;b&gt;на одном") {
		t.Fatalf("verified review: %d", code)
	}
	if _, body := e.client().get(page); !strings.Contains(body, "дыхании") || strings.Contains(body, "Неплохо") {
		t.Fatal("guest must see the published review and not the pending one")
	}
	short := strings.Repeat("слово ", 100)
	code, body := c.post(page+"review", url.Values{"kind": {"critique"}, "score": {"9"}, "text": {short}})
	if code != 422 || !strings.Contains(body, "от 1500 знаков") || !strings.Contains(body, strings.TrimSpace(short)) {
		t.Fatalf("short critique: %d, text kept: %v", code, strings.Contains(body, "слово слово"))
	}
	long := strings.Repeat("Рецензия по существу. ", 80)
	if code, body := c.post(page+"review", url.Values{"kind": {"critique"}, "score": {"9"}, "text": {long}}); code != 200 || !strings.Contains(body, "на модерацию") {
		t.Fatalf("critique: %d", code)
	}
	crit, _ := e.st.ReviewOf(e.user("critic").ID, ti.ID)
	if crit.Kind != "critique" || crit.Status != "pending" || crit.Score != 9 {
		t.Fatalf("the critique replaced the review: %+v", crit)
	}

	if _, body := boss.get("/admin/moderation"); !strings.Contains(body, "Рецензия по существу") {
		t.Fatal("critique not in the moderation queue")
	}
	boss.post("/admin/reviews/"+itoa(crit.ID), url.Values{"action": {"approve"}})
	if x, _ := e.st.ReviewByID(crit.ID); x.Status != "published" {
		t.Fatalf("after approve: %s", x.Status)
	}

	if code, _ := c.post("/reviews/"+itoa(crit.ID)+"/helpful", url.Values{}); code != 409 {
		t.Fatalf("own helpful: %d", code)
	}
	other := e.verified("reader")
	other.post("/reviews/"+itoa(crit.ID)+"/helpful", url.Values{})
	if x, _ := e.st.ReviewByID(crit.ID); len(x.Helpful) != 1 {
		t.Fatalf("helpful = %v", x.Helpful)
	}
	if code, _ := other.post("/admin/reviews/"+itoa(crit.ID), url.Values{"action": {"hide"}}); code != 403 {
		t.Fatalf("member hid a review: %d", code)
	}
	boss.post("/admin/reviews/"+itoa(crit.ID), url.Values{"action": {"hide"}, "back": {"1"}})
	if _, body := e.client().get(page); strings.Contains(body, "Рецензия по существу") {
		t.Fatal("hidden critique still public")
	}
	if _, body := c.get(page); !strings.Contains(body, "скрыт") {
		t.Fatal("the author must see their hidden critique marked")
	}
}

// TestCollectionsFlow: personal and public collections by e-mail status, adding from a
// setting page, privacy, ownership and deletion (COMMUNITY_RND §4).
func TestCollectionsFlow(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	ti := e.titleWith("open")
	page := titleURL(ti)
	if _, body := e.client().get(page); !strings.Contains(body, "чтобы собирать подборки") {
		t.Fatal("guest: no sign-in hint in the collections box")
	}
	fresh, _ := e.register("fresh", "fresh-password")
	if code, body := fresh.post("/collections/new", url.Values{"title": {"Публичная"}, "public": {"1"}}); code != 422 || !strings.Contains(body, "подтверждения почты") {
		t.Fatalf("unconfirmed public collection: %d", code)
	}
	// "into a new collection" from the setting page: personal, with the title in it
	if code, body := fresh.post("/collections/new", url.Values{"title": {"Посмотреть позже"}, "public": {"0"}, "title_id": {itoa(ti.ID)}}); code != 200 || !strings.Contains(body, "Подборка создана") || !strings.Contains(body, ti.Title) {
		t.Fatalf("personal collection: %d", code)
	}
	later := e.st.Collections(e.user("fresh").ID)[0]
	cu := "/collections/" + itoa(later.ID)
	if code, _ := e.client().get(cu); code != 404 {
		t.Fatalf("guest sees a personal collection: %d", code)
	}
	if code, _ := boss.get(cu); code != 200 {
		t.Fatalf("staff cannot see a personal collection: %d", code)
	}
	if _, body := e.client().get("/collections/"); strings.Contains(body, "Посмотреть позже") {
		t.Fatal("personal collection in the public list")
	}

	c := e.verified("curator")
	c.post("/collections/new", url.Values{"title": {"Детективы"}, "desc": {"с двойным дном"}, "public": {"1"}})
	det := e.st.Collections(e.user("curator").ID)[0]
	if !det.Public {
		t.Fatal("verified member's collection is not public")
	}
	if _, body := c.get(page); !strings.Contains(body, `action="`+page+`collect"`) || !strings.Contains(body, "Детективы") {
		t.Fatal("no add form with own collections on the setting page")
	}
	for i := 0; i < 2; i++ { // twice: no repeat
		if code, body := c.post(page+"collect", url.Values{"coll": {itoa(det.ID)}, "op": {"add"}, "title": {itoa(ti.ID)}, "back": {page + "#colls"}}); code != 200 || !strings.Contains(body, "Добавлено в подборку") {
			t.Fatalf("add from the setting page: %d", code)
		}
	}
	if got, _ := e.st.CollectionByID(det.ID); len(got.Items) != 1 {
		t.Fatalf("items = %v", got.Items)
	}
	if _, body := e.client().get("/collections/"); !strings.Contains(body, "Детективы") {
		t.Fatal("public collection not listed")
	}
	if code, _ := fresh.post(page+"collect", url.Values{"coll": {itoa(det.ID)}, "op": {"add"}, "title": {itoa(ti.ID)}}); code != 403 {
		t.Fatalf("someone else's collection: %d", code)
	}
	if code, _ := boss.post("/collections/"+itoa(det.ID)+"/edit", url.Values{"title": {"x"}}); code != 403 {
		t.Fatalf("staff edited a member's collection: %d", code)
	}
	c.post("/collections/"+itoa(det.ID)+"/items", url.Values{"op": {"remove"}, "title": {itoa(ti.ID)}})
	if got, _ := e.st.CollectionByID(det.ID); len(got.Items) != 0 {
		t.Fatalf("not removed: %v", got.Items)
	}
	if code, _ := c.post("/collections/"+itoa(det.ID)+"/delete", url.Values{}); code != 400 {
		t.Fatalf("delete without confirmation: %d", code)
	}
	c.post("/collections/"+itoa(det.ID)+"/delete", url.Values{"confirm": {"1"}})
	if _, ok := e.st.CollectionByID(det.ID); ok {
		t.Fatal("not deleted")
	}
}

// TestForumFlow: sections by level, reading as a guest, replies and topics by the
// forum right, staff-only announcements, closing, hiding and pages (COMMUNITY_RND §5).
func TestForumFlow(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	secs := e.st.Sections()
	if len(secs) != 6 {
		t.Fatalf("seed sections: %d", len(secs))
	}
	news, talk, club := secs[0], secs[1], secs[4]
	guest := e.client()
	if _, body := guest.get("/forum/"); !strings.Contains(body, "Требуется уровень допуска 2") || !strings.Contains(body, `href="/forum/`+itoa(talk.ID)+`"`) {
		t.Fatal("forum index: no lock or no open section link")
	}
	if code, _ := guest.get("/forum/" + itoa(club.ID)); code != 403 {
		t.Fatalf("guest in the closed club: %d", code)
	}
	fresh, _ := e.register("fresh", "fresh-password")
	if code, _ := fresh.post("/forum/"+itoa(talk.ID)+"/new", url.Values{"title": {"Тема"}, "text": {"x"}}); code != 403 {
		t.Fatalf("unconfirmed member started a topic: %d", code)
	}
	c := e.verified("talker")
	if code, _ := c.post("/forum/"+itoa(news.ID)+"/new", url.Values{"title": {"Новость"}, "text": {"x"}}); code != 403 {
		t.Fatalf("member posted an announcement: %d", code)
	}
	if code, body := c.post("/forum/"+itoa(talk.ID)+"/new", url.Values{"title": {"ab"}, "text": {"Короткий заголовок"}}); code != 422 || !strings.Contains(body, "Короткий заголовок") {
		t.Fatalf("short title: %d, text kept?", code)
	}
	if code, body := c.post("/forum/"+itoa(talk.ID)+"/new", url.Values{"title": {"«Первый мороз» без спойлеров"}, "text": {"Создаю тему <i>для</i> обсуждения"}}); code != 200 || !strings.Contains(body, "Тема создана") || !strings.Contains(body, "&lt;i&gt;для") {
		t.Fatalf("new topic: %d", code)
	}
	top := e.st.Topics(talk.ID)[0]
	tu := "/forum/t/" + itoa(top.ID)
	if _, body := guest.get(tu); !strings.Contains(body, "Создаю тему") || strings.Contains(body, `action="`+tu+`/reply"`) {
		t.Fatal("guest: cannot read the topic or got a reply form")
	}
	if code, _ := guest.post(tu+"/reply", url.Values{"text": {"x"}}); code != 403 {
		t.Fatalf("guest reply: %d", code)
	}
	if code, body := fresh.post(tu+"/reply", url.Values{"text": {"Ответ без подтверждённой почты"}}); code != 200 || !strings.Contains(body, "Ответ опубликован") {
		t.Fatalf("member reply: %d", code)
	}
	if code, _ := boss.post("/forum/"+itoa(news.ID)+"/new", url.Values{"title": {"Правила форума"}, "text": {"Будьте вежливы."}}); code != 200 {
		t.Fatalf("staff announcement: %d", code)
	}

	posts, _ := e.st.Posts(top.ID, 0, true, 0, 10)
	if code, _ := c.post("/forum/p/"+itoa(posts[1].ID)+"/mod", url.Values{"action": {"hide"}}); code != 403 {
		t.Fatalf("member hid a post: %d", code)
	}
	boss.post("/forum/p/"+itoa(posts[1].ID)+"/mod", url.Values{"action": {"hide"}})
	if _, body := guest.get(tu); strings.Contains(body, "без подтверждённой почты") {
		t.Fatal("hidden post visible to a guest")
	}
	if _, body := fresh.get(tu); !strings.Contains(body, "скрыто") {
		t.Fatal("the author does not see their hidden post marked")
	}
	if code, _ := c.post(tu+"/mod", url.Values{"action": {"close"}}); code != 403 {
		t.Fatalf("member closed a topic: %d", code)
	}
	boss.post(tu+"/mod", url.Values{"action": {"close"}})
	if code, _ := c.post(tu+"/reply", url.Values{"text": {"поздно"}}); code != 403 {
		t.Fatalf("reply to a closed topic: %d", code)
	}
	boss.post(tu+"/mod", url.Values{"action": {"open"}})
	for i := 0; i < postsPerPage; i++ {
		if _, err := e.st.AddPost(store.Post{TopicID: top.ID, UserID: e.user("talker").ID, Text: "ответ " + itoa(int64(i))}); err != nil {
			t.Fatal(err)
		}
	}
	if _, body := guest.get(tu + "?page=2"); !strings.Contains(body, `class="pager"`) || !strings.Contains(body, "ответ 29") || strings.Contains(body, "Создаю тему") {
		t.Fatal("second page")
	}
}

// TestProfileCommunity: a profile lists the member's published reviews and the
// collections the viewer may see; the menu links to the new sections.
func TestProfileCommunity(t *testing.T) {
	e := newEnv(t)
	ti := e.titleWith("open")
	c := e.verified("writer")
	c.post(titleURL(ti)+"review", url.Values{"kind": {"review"}, "score": {"7"}, "text": {"Хороший отзыв"}})
	c.post("/collections/new", url.Values{"title": {"Открытая подборка"}, "public": {"1"}})
	c.post("/collections/new", url.Values{"title": {"Тайная подборка"}, "public": {"0"}})
	_, body := e.client().get("/u/writer")
	if !strings.Contains(body, "Хороший отзыв") || !strings.Contains(body, "Открытая подборка") || strings.Contains(body, "Тайная подборка") {
		t.Fatal("profile: review, public collection or privacy")
	}
	if _, own := c.get("/u/writer"); !strings.Contains(own, "Тайная подборка") {
		t.Fatal("the owner must see their personal collection on the profile")
	}
	if !strings.Contains(body, `href="/forum/"`) || !strings.Contains(body, `href="/collections/"`) {
		t.Fatal("no forum or collections links in the menu")
	}
}
