// Achievements: awards kept once earned, timed moments set by staff, how far a member
// watched each part, and a member's counters for the award rules (ACHIEVEMENTS_RND §2, §4–§5).
package store

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"
)

const (
	opAward    = "award"
	opAwardDel = "award-"
	opTimed    = "timed"
	opTimedDel = "timed-"
	opWatch    = "watch"
)

// Award: an achievement a member got; ID is a catalogue id or "t:<timed id>".
type Award struct {
	UserID int64     `json:"user_id"`
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	By     int64     `json:"by,omitempty"` // staff who granted it, for manual ones
}

func awardKey(uid int64, id string) string { return strconv.FormatInt(uid, 10) + "|" + id }

// TimedAch is a moment of a part watched without seeking.
type TimedAch struct {
	ID      int64     `json:"id"`
	TitleID int64     `json:"title_id"`
	S       int       `json:"s,omitempty"`
	E       int       `json:"e,omitempty"`
	T       int       `json:"t"` // second
	Icon    string    `json:"icon"`
	Title   string    `json:"title"`
	Desc    string    `json:"desc,omitempty"`
	Created time.Time `json:"created"`
}

// Watch is how far a member got in a part.
type Watch struct {
	UserID  int64     `json:"user_id"`
	TitleID int64     `json:"title_id"`
	S       int       `json:"s,omitempty"`
	E       int       `json:"e,omitempty"`
	Pos     float64   `json:"pos"`
	Max     float64   `json:"max"`
	Dur     float64   `json:"dur"`
	Done    time.Time `json:"done,omitzero"` // first time ≥ 90 % was reached
	At      time.Time `json:"at"`
}

func watchKey(uid, tid int64, s, e int) string {
	return strconv.FormatInt(uid, 10) + "|" + strconv.FormatInt(tid, 10) + "|" + strconv.Itoa(s) + "|" + strconv.Itoa(e)
}

func (s *Store) applyAward(a *Award) {
	k := awardKey(a.UserID, a.ID)
	if _, ok := s.st.Awards[k]; !ok {
		s.awardsOf[a.UserID] = append(s.awardsOf[a.UserID], a.ID)
	}
	s.st.Awards[k] = a
}

func (s *Store) applyAwardDel(data json.RawMessage) error {
	var k string
	if err := json.Unmarshal(data, &k); err != nil {
		return err
	}
	a, ok := s.st.Awards[k]
	if !ok {
		return nil
	}
	delete(s.st.Awards, k)
	s.awardsOf[a.UserID] = slices.DeleteFunc(s.awardsOf[a.UserID], func(id string) bool { return id == a.ID })
	return nil
}

func (s *Store) applyTimed(t *TimedAch) {
	s.st.Timed[t.ID] = t
	s.bump(opTimed, t.ID)
}

func (s *Store) applyTimedDel(data json.RawMessage) error {
	var id int64
	if err := json.Unmarshal(data, &id); err != nil {
		return err
	}
	delete(s.st.Timed, id)
	return nil
}

func (s *Store) applyWatch(w *Watch) {
	s.st.Watches[watchKey(w.UserID, w.TitleID, w.S, w.E)] = w
}

// Grant stores an award unless the member has it; it reports whether it is new.
func (s *Store) Grant(uid int64, id string, by int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[uid]; !ok {
		return false, ErrNotFound
	}
	if _, ok := s.st.Awards[awardKey(uid, id)]; ok {
		return false, nil
	}
	return true, s.commit(opAward, &Award{UserID: uid, ID: id, At: s.now().UTC(), By: by})
}

// Revoke removes an award (only manual ones are revoked, by staff).
func (s *Store) Revoke(uid int64, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Awards[awardKey(uid, id)]; !ok {
		return ErrNotFound
	}
	return s.commit(opAwardDel, awardKey(uid, id))
}

// Awards lists a member's awards, newest first.
func (s *Store) Awards(uid int64) []Award {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.awardsOf[uid]
	out := make([]Award, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		out = append(out, *s.st.Awards[awardKey(uid, ids[i])])
	}
	return out
}

// AwardIDs is the cheap form for name icons: the member's award IDs, newest first.
func (s *Store) AwardIDs(uid int64) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.awardsOf[uid]
	out := make([]string, len(ids))
	for i, id := range ids {
		out[len(ids)-1-i] = id
	}
	return out
}

// Holders counts who has an award.
func (s *Store) Holders(id string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, a := range s.st.Awards {
		if a.ID == id {
			n++
		}
	}
	return n
}

// AddTimed stores a timed moment of an existing title.
func (s *Store) AddTimed(t TimedAch) (TimedAch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Titles[t.TitleID]; !ok {
		return TimedAch{}, ErrBadRef
	}
	t.ID, t.Created = s.maxID[opTimed]+1, s.now().UTC()
	return t, s.commit(opTimed, &t)
}

func (s *Store) DeleteTimed(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Timed[id]; !ok {
		return ErrNotFound
	}
	return s.commit(opTimedDel, id)
}

func (s *Store) TimedByID(id int64) (TimedAch, bool) { return get(s, s.st.Timed, id) }

// TimedOf lists the timed moments of a part (titleID 0 = all), by time.
func (s *Store) TimedOf(titleID int64, sn, en int) []TimedAch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []TimedAch
	for _, t := range s.st.Timed {
		if titleID == 0 || (t.TitleID == titleID && t.S == sn && t.E == en) {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b TimedAch) int {
		if a.TitleID != b.TitleID {
			return int(a.TitleID - b.TitleID)
		}
		return a.S*1e6 + a.E*1e4 - b.S*1e6 - b.E*1e4 + a.T - b.T
	})
	return out
}

// WatchGap: a part's position is written at most this often per member.
const WatchGap = 30 * time.Second

// SaveWatch records a position; done is set once ≥ 90 % of the part was reached.
// It reports false when the last write is too recent (and the position is not the end).
func (s *Store) SaveWatch(w Watch) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[w.UserID]; !ok {
		return false, ErrNotFound
	}
	if _, ok := s.st.Titles[w.TitleID]; !ok {
		return false, ErrBadRef
	}
	now := s.now().UTC()
	old := s.st.Watches[watchKey(w.UserID, w.TitleID, w.S, w.E)]
	ending := w.Dur > 0 && w.Pos >= 0.9*w.Dur
	if old != nil {
		if now.Sub(old.At) < WatchGap && !(ending && old.Done.IsZero()) {
			return false, nil
		}
		w.Max, w.Done = max(old.Max, w.Pos), old.Done
	} else {
		w.Max = w.Pos
	}
	if w.Done.IsZero() && w.Dur > 0 && w.Max >= 0.9*w.Dur {
		w.Done = now
	}
	w.At = now
	return true, s.commit(opWatch, &w)
}

func (s *Store) WatchOf(uid, tid int64, sn, en int) (Watch, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w, ok := s.st.Watches[watchKey(uid, tid, sn, en)]
	if !ok {
		return Watch{}, false
	}
	return *w, true
}

// UserStats are the counters of the award rules (ACHIEVEMENTS_RND §2).
type UserStats struct {
	Reviews, Critiques, Edits, ForumPosts, Uploads, WatchedMonth, BestCollectionFollowers int
	LeadSince                                                                             time.Time // earliest active lead, zero if none
}

// Stats counts a member's contributions in one pass over the store.
func (s *Store) Stats(uid int64) UserStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var st UserStats
	for _, r := range s.st.Reviews {
		if r.UserID == uid && r.Status == ReviewPublished {
			st.Reviews++
			if r.Kind == CritiqueKind {
				st.Critiques++
			}
		}
	}
	for _, r := range s.st.Revisions {
		if r.UserID == uid && r.Status == RevApplied {
			st.Edits++
		}
	}
	for _, r := range s.st.RefRevs {
		if r.UserID == uid && r.Status == RevApplied {
			st.Edits++
		}
	}
	for _, p := range s.st.Posts {
		if p.UserID == uid && !p.Hidden {
			st.ForumPosts++
		}
	}
	for _, u := range s.st.Uploads {
		if u.UserID == uid && u.Kind == UploadVideo && (u.Status == UpDone || u.Status == UpLazy) {
			st.Uploads++
		}
	}
	month := s.now().Add(-30 * 24 * time.Hour)
	for _, w := range s.st.Watches {
		if w.UserID == uid && !w.Done.IsZero() && w.Done.After(month) {
			st.WatchedMonth++
		}
	}
	for _, c := range s.st.Collections {
		if c.OwnerID == uid {
			st.BestCollectionFollowers = max(st.BestCollectionFollowers, len(s.followers["c:"+strconv.FormatInt(c.ID, 10)]))
		}
	}
	for _, l := range s.st.Leads {
		if l.UserID == uid && l.Status == LeadActive {
			since := l.ModAt
			if since.IsZero() {
				since = l.Created
			}
			if st.LeadSince.IsZero() || since.Before(st.LeadSince) {
				st.LeadSince = since
			}
		}
	}
	return st
}

func sortedAwards(m map[string]*Award) []*Award {
	out := make([]*Award, 0, len(m))
	for _, a := range m {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b *Award) int { return a.At.Compare(b.At) })
	return out
}

func sortedTimed(m map[int64]*TimedAch) []*TimedAch {
	out := make([]*TimedAch, 0, len(m))
	for _, t := range m {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *TimedAch) int { return int(a.ID - b.ID) })
	return out
}
