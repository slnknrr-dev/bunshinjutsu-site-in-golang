package store

import "testing"

// TestNotifications: unread counting, "read all" and single reads, the cap per
// member, and the state after reopen and snapshot (FEED_RND §4).
func TestNotifications(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, _ := s.CreateUser(User{Login: "a", Email: "a@example.org"})
	b, _ := s.CreateUser(User{Login: "b", Email: "b@example.org"})
	if _, err := s.Notify(Notification{UserID: 99, Kind: NotifReply}); err != ErrNotFound {
		t.Fatalf("unknown user: %v", err)
	}
	var ids []int64
	for i := 0; i < 3; i++ {
		n, _ := s.Notify(Notification{UserID: a.ID, Kind: NotifReply, Text: "x", Href: "/"})
		ids = append(ids, n.ID)
	}
	s.Notify(Notification{UserID: b.ID, Kind: NotifFollow})
	if s.Unread(a.ID) != 3 || s.Unread(b.ID) != 1 {
		t.Fatalf("unread a=%d b=%d", s.Unread(a.ID), s.Unread(b.ID))
	}
	if err := s.MarkRead(b.ID, ids[0]); err != ErrNotFound {
		t.Fatalf("reading someone else's: %v", err)
	}
	s.MarkRead(a.ID, ids[2])
	if got := s.Notifications(a.ID); s.Unread(a.ID) != 2 || got[0].ID != ids[2] || !got[0].Read || got[1].Read {
		t.Fatalf("after one read: unread %d, %+v", s.Unread(a.ID), got)
	}
	s.MarkAllRead(a.ID)
	n, _ := s.Notify(Notification{UserID: a.ID, Kind: NotifEpisode})
	check := func(s *Store, when string) {
		t.Helper()
		if s.Unread(a.ID) != 1 || s.Unread(b.ID) != 1 {
			t.Fatalf("%s: unread a=%d b=%d", when, s.Unread(a.ID), s.Unread(b.ID))
		}
		if got := s.Notifications(a.ID); len(got) != 4 || got[0].ID != n.ID || got[0].Read {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	check(s, "live")
	s.Close()
	s = open(t, dir)
	check(s, "after reopen")
	s.Compact()
	s.Close()
	s = open(t, dir)
	defer s.Close()
	check(s, "after snapshot")
	for i := 0; i < MaxNotifs+10; i++ {
		s.Notify(Notification{UserID: b.ID, Kind: NotifReply})
	}
	if got := s.Notifications(b.ID); len(got) != MaxNotifs {
		t.Fatalf("cap: %d", len(got))
	}
	if _, ok := s.NotificationByID(ids[0]); !ok {
		t.Fatal("the cap of b dropped a's notification")
	}
}
