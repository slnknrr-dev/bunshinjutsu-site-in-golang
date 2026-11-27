package store

import (
	"testing"
	"time"
)

// TestAchievementsStore: awards once and in order across the journal and a snapshot; timed moments;
// watch writes are spaced and mark the part done at 90 %; the counters (ACHIEVEMENTS_RND §5).
func TestAchievementsStore(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	clock := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	u, _ := s.CreateUser(User{Login: "a", Email: "a@x", Role: "verified"})
	ti, _ := s.PutTitle(Title{Slug: "x", Title: "X", Kind: "serial", Seasons: []Season{{N: 1, Episodes: 3, Aired: 3}}})

	if ok, _ := s.Grant(u.ID, "mail", 0); !ok {
		t.Fatal("first grant")
	}
	clock = clock.Add(time.Minute)
	if ok, _ := s.Grant(u.ID, "mail", 0); ok {
		t.Fatal("granted twice")
	}
	s.Grant(u.ID, "critic", 0)
	if _, err := s.Grant(999, "mail", 0); err != ErrNotFound {
		t.Fatalf("unknown user: %v", err)
	}
	tm, err := s.AddTimed(TimedAch{TitleID: ti.ID, S: 1, E: 2, T: 90, Icon: "★", Title: "Момент"})
	if err != nil || tm.ID != 1 {
		t.Fatalf("timed: %+v %v", tm, err)
	}
	if _, err := s.AddTimed(TimedAch{TitleID: 999}); err != ErrBadRef {
		t.Fatalf("timed of no title: %v", err)
	}

	if ok, _ := s.SaveWatch(Watch{UserID: u.ID, TitleID: ti.ID, S: 1, E: 1, Pos: 100, Dur: 1000}); !ok {
		t.Fatal("first watch")
	}
	clock = clock.Add(10 * time.Second)
	if ok, _ := s.SaveWatch(Watch{UserID: u.ID, TitleID: ti.ID, S: 1, E: 1, Pos: 200, Dur: 1000}); ok {
		t.Fatal("a watch 10 s later written")
	}
	if ok, _ := s.SaveWatch(Watch{UserID: u.ID, TitleID: ti.ID, S: 1, E: 1, Pos: 950, Dur: 1000}); !ok {
		t.Fatal("the end of a part is always written")
	}
	clock = clock.Add(time.Minute)
	s.SaveWatch(Watch{UserID: u.ID, TitleID: ti.ID, S: 1, E: 1, Pos: 30, Dur: 1000})
	w, _ := s.WatchOf(u.ID, ti.ID, 1, 1)
	if w.Pos != 30 || w.Max != 950 || w.Done.IsZero() {
		t.Fatalf("watch %+v", w)
	}
	if st := s.Stats(u.ID); st.WatchedMonth != 1 {
		t.Fatalf("stats %+v", st)
	}
	s.Close()

	check := func(when string) {
		t.Helper()
		if ids := s.AwardIDs(u.ID); len(ids) != 2 || ids[0] != "critic" || ids[1] != "mail" {
			t.Fatalf("%s: awards %v", when, ids)
		}
		if len(s.TimedOf(ti.ID, 1, 2)) != 1 || len(s.TimedOf(ti.ID, 1, 1)) != 0 || len(s.TimedOf(0, 0, 0)) != 1 {
			t.Fatalf("%s: timed lists", when)
		}
		if w, ok := s.WatchOf(u.ID, ti.ID, 1, 1); !ok || w.Max != 950 {
			t.Fatalf("%s: watch lost", when)
		}
	}
	s = open(t, dir)
	check("journal")
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open(t, dir)
	check("snapshot")
	s.Revoke(u.ID, "critic")
	s.DeleteTimed(1)
	s.Close()
	s = open(t, dir)
	defer s.Close()
	if ids := s.AwardIDs(u.ID); len(ids) != 1 || ids[0] != "mail" {
		t.Fatalf("after revoke: %v", ids)
	}
	if len(s.TimedOf(0, 0, 0)) != 0 {
		t.Fatal("deleted timed survived")
	}
}
