package web

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bunshinjutsu/internal/store"
)

// TestAchievements: rules checked after a member's forms and on the profile, icons next to the
// name, a notification of its own kind, the staff-only "connoisseur" (ACHIEVEMENTS_RND §2–§3).
func TestAchievements(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	a := e.verified("alice")
	alice := e.user("alice")
	has := func(id string) bool { return slices.Contains(e.st.AwardIDs(alice.ID), id) }
	if !has("mail") {
		t.Fatal("a confirmed address gives no award")
	}
	if n := e.st.Notifications(alice.ID); len(n) == 0 || n[0].Kind != store.NotifAward || !strings.Contains(n[0].Text, "Почта подтверждена") {
		t.Fatalf("notification %+v", n)
	}
	if _, body := e.client().get("/u/alice"); !strings.Contains(body, `id="achs"`) {
		t.Fatal("no achievements block")
	}

	var ti store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 && len(x.Seasons) > 0 {
			ti = x
			break
		}
	}
	a.post(titleURL(ti)+"review", url.Values{"kind": {"review"}, "score": {"8"}, "text": {"Хорошо"}})
	if !has("first-review") {
		t.Fatal("first review")
	}
	if _, body := e.client().get(titleURL(ti)); !strings.Contains(body, `class="uicon" title="Первый мороз">❄`) {
		t.Fatal("no icon next to the name")
	}
	if has("critic") || has("veteran") || has("marathon") {
		t.Fatal("awards ahead of their rules")
	}

	// critiques, age and watching, checked when the profile is opened
	for i, x := range e.st.Titles()[1:6] {
		if _, err := e.st.SaveReview(store.Review{TitleID: x.ID, UserID: alice.ID, Kind: store.CritiqueKind, Score: 7, Text: strings.Repeat("р", 1500+i), Status: store.ReviewPublished}); err != nil {
			t.Fatal(err)
		}
	}
	u := e.user("alice")
	u.Created = time.Now().AddDate(-4, 0, 0)
	e.st.PutUser(u)
	for ep := 1; ep <= 100; ep++ {
		e.st.SaveWatch(store.Watch{UserID: alice.ID, TitleID: ti.ID, S: 1, E: ep, Pos: 95, Dur: 100})
	}
	e.client().get("/u/alice")
	for _, id := range []string{"critic", "veteran", "marathon"} {
		if !has(id) {
			t.Fatalf("%s not given; has %v", id, e.st.AwardIDs(alice.ID))
		}
	}
	if _, body := e.client().get("/u/alice"); strings.Count(body, `class="uicon"`) < 3 {
		t.Fatal("three icons expected")
	}

	// connoisseur: staff only
	if code, _ := a.post("/u/alice/award", url.Values{"action": {"grant"}}); code != 403 {
		t.Fatalf("member crowned: %d", code)
	}
	boss.post("/u/alice/award", url.Values{"action": {"grant"}})
	if !has("connoisseur") {
		t.Fatal("not crowned")
	}
	if _, body := boss.get("/u/alice"); !strings.Contains(body, "Снять «Я — ценитель»") {
		t.Fatal("no revoke button")
	}
	boss.post("/u/alice/award", url.Values{"action": {"revoke"}})
	if has("connoisseur") {
		t.Fatal("not revoked")
	}
	if code, body := e.client().get("/achievements"); code != 200 || strings.Count(body, `class="ach `) != len(achievements) || !strings.Contains(body, "Ачивки по таймингу") {
		t.Fatalf("achievements page: %d", code)
	}
}

// TestWatchingAndTimed: positions are saved and resumed, a timed moment is granted once and only
// for a part with video the member may watch; staff manage moments (ACHIEVEMENTS_RND §4).
func TestWatchingAndTimed(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	a := e.verified("alice")
	var ti, locked store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 && len(x.Seasons) > 0 && ti.ID == 0 && len(e.st.TimedOf(x.ID, 1, 1)) == 0 {
			ti = x
		} else if !x.Draft && x.Access == 0 && len(x.Seasons) > 0 && locked.ID == 0 {
			locked = x
		}
	}
	locked.Access = 3
	e.st.PutTitle(locked)
	ep := titleURL(ti) + "season-1/episode-1"
	part := url.Values{"title": {itoa(ti.ID)}, "s": {"1"}, "e": {"1"}}
	with := func(kv ...string) url.Values {
		v := url.Values{}
		for k, x := range part {
			v[k] = x
		}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	if code, _ := a.post("/watch", with("pos", "120", "dur", "1440")); code != 200 {
		t.Fatalf("watch: %d", code)
	}
	if code, _ := a.post("/watch", with("pos", "150", "dur", "1440")); code != 204 {
		t.Fatalf("a second watch at once: %d", code)
	}
	if code, _ := a.post("/watch", with("pos", "abc", "dur", "1440")); code != 400 {
		t.Fatalf("bad position: %d", code)
	}
	if code, _ := a.post("/watch", url.Values{"title": {itoa(locked.ID)}, "s": {"1"}, "e": {"1"}, "pos": {"1"}, "dur": {"10"}}); code != 400 {
		t.Fatalf("a part above the access level: %d", code)
	}
	if _, body := a.get(ep); !strings.Contains(body, "&#34;resumed&#34;:true") || !strings.Contains(body, "&#34;start&#34;:120") {
		// the player only appears with video: make some
		dir := filepath.Join(e.root, "media", ti.Slug, "s1e1")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "master.m3u8"), []byte("#EXTM3U\n"), 0o644)
		if _, body = a.get(ep); !strings.Contains(body, "&#34;resumed&#34;:true") || !strings.Contains(body, "&#34;start&#34;:120") {
			t.Fatal("no resume in the player")
		}
	}
	if _, body := a.get(ep + "?t=30"); !strings.Contains(body, "&#34;start&#34;:30") || strings.Contains(body, "&#34;resumed&#34;:true") {
		t.Fatal("?t= must win over the saved position")
	}

	// staff add a moment; the player gets it
	if code, _ := boss.post("/admin/timed", url.Values{"title": {itoa(ti.ID)}, "s": {"1"}, "e": {"1"}, "at": {"7:99"}, "icon": {"★"}, "name": {"x"}}); code != 422 {
		t.Fatalf("bad time: %d", code)
	}
	if code, _ := a.post("/admin/timed", url.Values{"title": {itoa(ti.ID)}, "s": {"1"}, "e": {"1"}, "at": {"1:00"}, "icon": {"★"}, "name": {"x"}}); code != 403 {
		t.Fatalf("member added a moment: %d", code)
	}
	boss.post("/admin/timed", url.Values{"title": {itoa(ti.ID)}, "s": {"1"}, "e": {"1"}, "at": {"1:30"}, "icon": {"🌉"}, "name": {"Мост"}, "desc": {"Без перемотки"}})
	moments := e.st.TimedOf(ti.ID, 1, 1)
	if len(moments) != 1 || moments[0].T != 90 {
		t.Fatalf("moments %+v", moments)
	}
	id := itoa(moments[0].ID)
	if _, body := a.get(ep); !strings.Contains(body, "спрятана ачивка") || !strings.Contains(body, "&#34;title&#34;:&#34;Мост&#34;") {
		t.Fatal("the player does not know the moment")
	}
	if code, _ := e.client().post("/achievements/timed/"+id, url.Values{}); code != 401 {
		t.Fatalf("guest claim: %d", code)
	}
	if code, body := a.post("/achievements/timed/"+id, url.Values{}); code != 200 || !strings.Contains(body, `"new":true`) {
		t.Fatalf("claim: %d %s", code, body)
	}
	if _, body := a.post("/achievements/timed/"+id, url.Values{}); !strings.Contains(body, `"new":false`) {
		t.Fatal("granted twice")
	}
	if _, body := a.get("/u/alice"); !strings.Contains(body, "Ачивки по таймингу") || !strings.Contains(body, "Мост") {
		t.Fatal("the moment is not on the profile")
	}
	noVideo, _ := e.st.AddTimed(store.TimedAch{TitleID: ti.ID, S: 1, E: 2, T: 10, Icon: "✉", Title: "Письмо"})
	if code, _ := a.post("/achievements/timed/"+itoa(noVideo.ID), url.Values{}); code != 409 {
		t.Fatalf("a part without video: %d", code)
	}
	hidden, _ := e.st.AddTimed(store.TimedAch{TitleID: locked.ID, S: 1, E: 1, T: 10, Icon: "✉", Title: "Закрытое"})
	if code, _ := a.post("/achievements/timed/"+itoa(hidden.ID), url.Values{}); code != 404 {
		t.Fatalf("above the access level: %d", code)
	}
	boss.post("/admin/timed/"+id, url.Values{})
	if len(e.st.TimedOf(ti.ID, 1, 1)) != 0 {
		t.Fatal("not deleted")
	}
}
