// Notifications: replies, moderation decisions, new followers and new episodes.
// "Read" is one event for "everything up to an ID" or a single ID; the newest
// MaxNotifs per member are kept, older ones dropped in apply (FEED_RND §4).
package store

import (
	"encoding/json"
	"slices"
	"time"
)

const (
	opNotif     = "notif"
	opNotifRead = "notifread"

	MaxNotifs = 300

	NotifReply      = "reply"
	NotifModeration = "moderation"
	NotifFollow     = "follow"
	NotifEpisode    = "episode"
	NotifAward      = "award" // ACHIEVEMENTS_RND §2
)

type Notification struct {
	ID     int64     `json:"id"`
	UserID int64     `json:"user_id"`
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Href   string    `json:"href"`
	At     time.Time `json:"at"`
}

// NotifRead is a member's read state: all IDs up to UpTo, plus single ones above it.
type NotifRead struct {
	UpTo int64   `json:"up_to"`
	One  []int64 `json:"one,omitempty"`
}

type notifReadEvent struct {
	UserID int64 `json:"user_id"`
	UpTo   int64 `json:"up_to,omitempty"`
	One    int64 `json:"one,omitempty"`
}

func (s *Store) applyNotif(n *Notification) {
	if _, ok := s.st.Notifs[n.ID]; !ok {
		list := append(s.notifsOf[n.UserID], n.ID)
		for len(list) > MaxNotifs {
			delete(s.st.Notifs, list[0])
			list = list[1:]
		}
		s.notifsOf[n.UserID] = list
	}
	s.st.Notifs[n.ID] = n
	s.bump(opNotif, n.ID)
}

func (s *Store) applyNotifRead(data json.RawMessage) error {
	var ev notifReadEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		return err
	}
	r := s.st.NotifReads[ev.UserID]
	if r == nil {
		r = &NotifRead{}
		s.st.NotifReads[ev.UserID] = r
	}
	if ev.UpTo > r.UpTo {
		r.UpTo = ev.UpTo
	}
	if ev.One > r.UpTo && !slices.Contains(r.One, ev.One) {
		r.One = append(r.One, ev.One)
	}
	r.One = slices.DeleteFunc(r.One, func(id int64) bool { return id <= r.UpTo })
	return nil
}

// Notify stores a notification for a member.
func (s *Store) Notify(n Notification) (Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[n.UserID]; !ok {
		return Notification{}, ErrNotFound
	}
	n.ID, n.At = s.maxID[opNotif]+1, s.now().UTC()
	return n, s.commit(opNotif, &n)
}

func (s *Store) isRead(uid, id int64) bool {
	r := s.st.NotifReads[uid]
	return r != nil && (id <= r.UpTo || slices.Contains(r.One, id))
}

// NotifView is a notification with its read mark.
type NotifView struct {
	Notification
	Read bool
}

// Notifications lists a member's notifications, newest first.
func (s *Store) Notifications(uid int64) []NotifView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.notifsOf[uid]
	out := make([]NotifView, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		out = append(out, NotifView{*s.st.Notifs[ids[i]], s.isRead(uid, ids[i])})
	}
	return out
}

func (s *Store) NotificationByID(id int64) (Notification, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.st.Notifs[id]
	if !ok {
		return Notification{}, false
	}
	return *n, true
}

// Unread counts a member's unread notifications.
func (s *Store) Unread(uid int64) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, id := range s.notifsOf[uid] {
		if !s.isRead(uid, id) {
			n++
		}
	}
	return n
}

// MarkAllRead marks everything the member has as read, in one event.
func (s *Store) MarkAllRead(uid int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.notifsOf[uid]
	if len(ids) == 0 || s.isRead(uid, ids[len(ids)-1]) && len(s.st.NotifReads[uid].One) == 0 {
		return nil
	}
	return s.commit(opNotifRead, notifReadEvent{UserID: uid, UpTo: ids[len(ids)-1]})
}

// MarkRead marks one notification as read (no event if it already is).
func (s *Store) MarkRead(uid, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.st.Notifs[id]
	if !ok || n.UserID != uid {
		return ErrNotFound
	}
	if s.isRead(uid, id) {
		return nil
	}
	return s.commit(opNotifRead, notifReadEvent{UserID: uid, One: id})
}

func sortedNotifs(m map[int64]*Notification) []*Notification {
	out := make([]*Notification, 0, len(m))
	for _, n := range m {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b *Notification) int { return int(a.ID - b.ID) })
	return out
}

// MailDefaults: replies and new episodes go by e-mail unless the member says otherwise.
var MailDefaults = map[string]bool{NotifReply: true, NotifModeration: false, NotifFollow: false, NotifEpisode: true}

// WantsMail tells whether a notification kind goes to the member's e-mail.
func (u *User) WantsMail(kind string) bool {
	if u.NotifMail != nil {
		if v, ok := u.NotifMail[kind]; ok {
			return v
		}
	}
	return MailDefaults[kind]
}
