package web

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"bunshinjutsu/internal/store"
)

// TestChanges: /changes.json is what a guest may see from everyone — public reviews, collections
// and open topics; never a private collection, a members-only topic or a draft's review (CLI_RND §6).
func TestChanges(t *testing.T) {
	e := newEnv(t)
	star := e.verified("star")
	starID := e.user("star").ID
	var open, draft store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 {
			if open.ID == 0 {
				open = x
			} else if draft.ID == 0 {
				draft = x
			}
		}
	}
	star.post(titleURL(open)+"review", url.Values{"kind": {"review"}, "score": {"8"}, "text": {"Открытый отзыв"}})
	star.post(titleURL(draft)+"review", url.Values{"kind": {"review"}, "score": {"7"}, "text": {"Отзыв на будущий черновик"}})
	draft.Draft = true
	if _, err := e.st.PutTitle(draft); err != nil {
		t.Fatal(err)
	}
	star.post("/collections/new", url.Values{"title": {"Публичная звезды"}, "public": {"1"}})
	star.post("/collections/new", url.Values{"title": {"Личная звезды"}, "public": {"0"}})
	secs := e.st.Sections()
	star.post("/forum/"+itoa(secs[1].ID)+"/new", url.Values{"title": {"Открытая тема"}, "text": {"x"}})
	if _, _, err := e.st.NewTopic(store.Topic{SectionID: secs[4].ID, UserID: starID, Title: "Тема закрытого клуба"}, "x"); err != nil {
		t.Fatal(err)
	}

	get := func(q string) []change {
		code, body := e.client().get("/changes.json" + q)
		if code != 200 {
			t.Fatalf("changes%s: %d", q, code)
		}
		var out []change
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := get("")
	text := ""
	for _, c := range all {
		text += c.Text + " | "
		if !strings.HasPrefix(c.URL, e.ts.URL+"/") {
			t.Fatalf("relative url %q", c.URL)
		}
	}
	for _, want := range []string{"Открытый отзыв", "Публичная звезды", "Открытая тема"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	for _, bad := range []string{"будущий черновик", "Личная звезды", "закрытого клуба"} {
		if strings.Contains(text, bad) {
			t.Fatalf("a guest sees %q", bad)
		}
	}
	if len(all) < 2 || all[0].At.Before(all[len(all)-1].At) {
		t.Fatal("not newest first")
	}
	after := get("?after=" + strconv.FormatInt(all[1].At.UnixNano(), 10))
	if len(after) != 1 || after[0].Text != all[0].Text {
		t.Fatalf("after: %d", len(after))
	}
	if n := len(get("?after=" + strconv.FormatInt(time.Now().Add(time.Hour).UnixNano(), 10))); n != 0 {
		t.Fatalf("future: %d", n)
	}
}
