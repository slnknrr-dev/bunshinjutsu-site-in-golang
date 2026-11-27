package web

import (
	"regexp"
	"strconv"

	"bunshinjutsu/internal/store"
	"net/url"
	"strings"
	"testing"
	"time"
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
	for _, want := range []string{"Отзыв звезды", "Публичная звезды", "Открытая тема звезды", "вышла 1 новая серия", "страница обновлена: биография"} {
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

// TestNotificationsFlow: replies, moderation decisions, followers and new episodes
// reach the right member once; the bell counts; opening and "read all" (FEED_RND §4).
func TestNotificationsFlow(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	a := e.verified("alice")
	b := e.verified("bob")
	aliceID := e.user("alice").ID
	e.st.MarkAllRead(aliceID) // "Получена ачивка «Почта подтверждена»" (ACHIEVEMENTS_RND §2)
	unread := func() int { return e.st.Unread(aliceID) }

	// a reply to alice's comment
	ti := e.titleWith("open")
	page := titleURL(ti)
	a.post("/comment", url.Values{"thread": {store.ThreadKey(ti.ID, 0, 0)}, "back": {page}, "text": {"Мой комментарий"}})
	parent := e.st.Thread(store.ThreadKey(ti.ID, 0, 0), 0, false)
	b.post("/comment", url.Values{"thread": {store.ThreadKey(ti.ID, 0, 0)}, "back": {page}, "text": {"Согласен!"}, "parent": {itoa(parent[len(parent)-1].ID)}})
	a.post("/comment", url.Values{"thread": {store.ThreadKey(ti.ID, 0, 0)}, "back": {page}, "text": {"Отвечаю себе"}, "parent": {itoa(parent[len(parent)-1].ID)}})
	if unread() != 1 {
		t.Fatalf("after a reply: %d unread (own replies must not count)", unread())
	}
	if _, body := a.get("/"); !strings.Contains(body, `class="bell"`) || !strings.Contains(body, "<b>1</b>") {
		t.Fatal("the bell does not show 1")
	}
	ns := e.st.Notifications(aliceID)
	if !strings.Contains(ns[0].Text, "bob ответил(а) на ваш комментарий") || !strings.HasPrefix(ns[0].Href, page+"#c") {
		t.Fatalf("reply notification: %+v", ns[0])
	}
	if code, body := a.get("/notifications/" + itoa(ns[0].ID)); code != 200 || !strings.Contains(body, "Согласен!") || unread() != 0 {
		t.Fatalf("opening: %d, unread %d", code, unread())
	}
	if code, _ := b.get("/notifications/" + itoa(ns[0].ID)); code != 404 {
		t.Fatalf("someone else's notification: %d", code)
	}

	// a follower, once a day even after unfollow and follow again
	for i := 0; i < 3; i++ {
		b.post("/follow", url.Values{"target": {"u:" + itoa(aliceID)}})
	}
	if unread() != 1 || !strings.Contains(e.st.Notifications(aliceID)[0].Text, "bob подписался(ась)") {
		t.Fatalf("follow notifications: %d", unread())
	}

	// a critique decision
	a.post(page+"review", url.Values{"kind": {"critique"}, "score": {"7"}, "text": {strings.Repeat("Рецензия. ", 160)}})
	rv, _ := e.st.ReviewOf(aliceID, ti.ID)
	boss.post("/admin/reviews/"+itoa(rv.ID), url.Values{"action": {"reject"}, "note": {"мало по существу"}})
	if n := e.st.Notifications(aliceID)[0]; n.Kind != "moderation" || !strings.Contains(n.Text, "отклонено — мало по существу") {
		t.Fatalf("decision: %+v", n)
	}

	// forum: a reply in alice's topic
	sec := e.st.Sections()[1]
	a.post("/forum/"+itoa(sec.ID)+"/new", url.Values{"title": {"Тема Алисы"}, "text": {"x"}})
	top := e.st.TopicsBy(aliceID)[0]
	b.post("/forum/t/"+itoa(top.ID)+"/reply", url.Values{"text": {"Ответ Боба"}})
	if n := e.st.Notifications(aliceID)[0]; !strings.Contains(n.Text, "в теме «Тема Алисы»") {
		t.Fatalf("forum reply: %+v", n)
	}

	// a new episode: bob suggests it on a community title, boss accepts; alice tracks the title
	var tt store.Title
	for _, x := range e.st.Titles() {
		if aired, n := x.AiredEpisodes(); !x.Draft && x.Access == 0 && aired < n && len(x.Seasons) > 0 {
			tt = x
			break
		}
	}
	tt.EditPreset = "open" // verified members suggest with premoderation, staff accept
	tt, _ = e.st.PutTitle(tt)
	a.post("/follow", url.Values{"target": {"t:" + itoa(tt.ID)}})
	f := form(tt)
	for i := range tt.Seasons {
		if tt.Seasons[i].Aired < tt.Seasons[i].Episodes {
			f["s_aired"][i] = strconv.Itoa(tt.Seasons[i].Aired + 1)
			break
		}
	}
	f.Set("summary", "новая серия")
	if code, _ := b.post(titleURL(tt)+"edit", f); code != 200 {
		t.Fatalf("suggest: %d", code)
	}
	revs := e.st.PendingRevisions()
	boss.post("/admin/revisions/"+itoa(revs[len(revs)-1].ID), url.Values{"action": {"approve"}})
	if n := e.st.Notifications(aliceID)[0]; n.Kind != "episode" || !strings.Contains(n.Text, "вышла 1 новая серия") {
		t.Fatalf("episode: %+v", n)
	}
	if n := e.st.Notifications(e.user("bob").ID)[0]; n.Kind != "moderation" || !strings.Contains(n.Text, "принято") {
		t.Fatalf("bob's edit decision: %+v", n)
	}

	if _, body := a.get("/notifications?f=episode"); !strings.Contains(body, "новая серия") || strings.Contains(body, "подписался") {
		t.Fatal("the episode tab")
	}
	a.post("/notifications/read", url.Values{})
	if unread() != 0 {
		t.Fatalf("after read all: %d", unread())
	}
}

// noMail fails if a message arrives within d.
func (e *env) noMail(d time.Duration) {
	e.t.Helper()
	select {
	case m := <-e.mail:
		e.t.Fatalf("unexpected mail to %s: %s", m.To, m.Subject)
	case <-time.After(d):
	}
}

// TestNotificationMail: defaults, opting out, unconfirmed addresses and the
// one-an-hour limit for new episodes of a title (FEED_RND §4).
func TestNotificationMail(t *testing.T) {
	e := newEnv(t)
	a := e.verified("alice")
	b := e.verified("bob")
	aliceID, bobID := e.user("alice").ID, e.user("bob").ID
	ti := e.titleWith("open")
	key := store.ThreadKey(ti.ID, 0, 0)
	a.post("/comment", url.Values{"thread": {key}, "back": {titleURL(ti)}, "text": {"Вопрос"}})
	th := e.st.Thread(key, 0, false)
	b.post("/comment", url.Values{"thread": {key}, "back": {titleURL(ti)}, "text": {"Ответ"}, "parent": {itoa(th[len(th)-1].ID)}})
	m := e.nextMail()
	if m.To != "alice@example.org" || !strings.Contains(m.Subject, "Вам ответили") || !strings.Contains(m.Text, "bob ответил(а)") || !strings.Contains(m.Text, "/account#notify") {
		t.Fatalf("reply mail: %+v", m)
	}
	b.post("/follow", url.Values{"target": {"u:" + itoa(aliceID)}}) // follow mails are off by default
	e.noMail(150 * time.Millisecond)

	if _, body := a.get("/account"); !strings.Contains(body, `name="mail_reply" value="1" checked`) {
		t.Fatal("the reply default is not shown checked")
	}
	a.post("/account/notify", url.Values{"mail_follow": {"1"}}) // reply off, follow on
	b.post("/comment", url.Values{"thread": {key}, "back": {titleURL(ti)}, "text": {"Ещё ответ"}, "parent": {itoa(th[len(th)-1].ID)}})
	e.noMail(150 * time.Millisecond)

	fresh, _ := e.register("fresh", "fresh-password") // unconfirmed: never mailed, even when asked for
	fresh.post("/account/notify", url.Values{"mail_follow": {"1"}})
	b.post("/follow", url.Values{"target": {"u:" + itoa(e.user("fresh").ID)}})
	e.noMail(150 * time.Millisecond)

	// two episode notifications of one title within an hour: one mail
	e.st.ToggleFollow(bobID, "t:"+itoa(ti.ID))
	srvNotify := func() {
		n, _ := e.st.Notify(store.Notification{UserID: bobID, Kind: store.NotifEpisode, Text: "серия", Href: titleURL(ti)})
		e.srv.mailNotif(n)
	}
	srvNotify()
	if m := e.nextMail(); m.To != "bob@example.org" || !strings.Contains(m.Subject, "Новая серия") {
		t.Fatalf("episode mail: %+v", m)
	}
	srvNotify()
	e.noMail(150 * time.Millisecond)
}
