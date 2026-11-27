// Follows: a member follows a user, person, studio, collection or title; the
// target is a string "u:<id>", "p:<slug>", "s:<slug>", "c:<id>", "t:<id>".
// Follower lists are derived in apply (FEED_RND §2).
package store

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	opFollow    = "follow"
	opFollowDel = "follow-"

	MaxFollows = 1000
)

type Follow struct {
	UserID int64     `json:"user_id"`
	Target string    `json:"target"`
	At     time.Time `json:"at"`
}

func followKey(uid int64, target string) string { return strconv.FormatInt(uid, 10) + "|" + target }

func (s *Store) applyFollow(f *Follow) {
	k := followKey(f.UserID, f.Target)
	if _, ok := s.st.Follows[k]; !ok {
		s.followers[f.Target] = append(s.followers[f.Target], f.UserID)
	}
	s.st.Follows[k] = f
}

func (s *Store) applyFollowDel(data json.RawMessage) error {
	var k string
	if err := json.Unmarshal(data, &k); err != nil {
		return err
	}
	f, ok := s.st.Follows[k]
	if !ok {
		return nil
	}
	delete(s.st.Follows, k)
	if i := slices.Index(s.followers[f.Target], f.UserID); i >= 0 {
		s.followers[f.Target] = slices.Delete(s.followers[f.Target], i, i+1)
	}
	return nil
}

// ToggleFollow follows the target or stops following it; it reports the new state.
// The caller checks that the target exists and is visible.
func (s *Store) ToggleFollow(uid int64, target string) (bool, error) {
	if target == "" || len(target) > 200 || !strings.Contains(target, ":") {
		return false, ErrBadRef
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[uid]; !ok {
		return false, ErrNotFound
	}
	k := followKey(uid, target)
	if _, ok := s.st.Follows[k]; ok {
		return false, s.commit(opFollowDel, k)
	}
	n := 0
	for _, f := range s.st.Follows {
		if f.UserID == uid {
			n++
		}
	}
	if n >= MaxFollows {
		return false, ErrTooMany
	}
	return true, s.commit(opFollow, &Follow{UserID: uid, Target: target, At: s.now().UTC()})
}

func (s *Store) Follows(uid int64, target string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.st.Follows[followKey(uid, target)]
	return ok
}

// Followers lists the members who follow a target, in the order they followed.
func (s *Store) Followers(target string) []int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.followers[target])
}

// Following lists a member's targets, newest first.
func (s *Store) Following(uid int64) []Follow {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Follow
	for _, f := range s.st.Follows {
		if f.UserID == uid {
			out = append(out, *f)
		}
	}
	slices.SortFunc(out, func(a, b Follow) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(a.Target, b.Target)
	})
	return out
}

// sortedFollows keeps follower lists in follow order when a snapshot is loaded.
func sortedFollows(m map[string]*Follow) []*Follow {
	out := make([]*Follow, 0, len(m))
	for _, f := range m {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b *Follow) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(followKey(a.UserID, a.Target), followKey(b.UserID, b.Target))
	})
	return out
}
