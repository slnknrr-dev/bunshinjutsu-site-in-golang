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
