// Frames: pictures captured from the player for posts and quotes (PERSONA_RND §9).
package store

import (
	"slices"
	"time"
)

const (
	opFrame = "frame"

	MaxFramesPerUser = 500
)

type Frame struct {
	ID      int64     `json:"id"`
	TitleID int64     `json:"title_id"`
	S       int       `json:"s,omitempty"`
	E       int       `json:"e,omitempty"`
	T       int       `json:"t"`
	UserID  int64     `json:"user_id"`
	Created time.Time `json:"created"`
}

func (s *Store) applyFrame(f *Frame) {
	s.st.Frames[f.ID] = f
	s.bump(opFrame, f.ID)
}

// AddFrame stores a captured frame of an existing title; the picture is written by the caller.
func (s *Store) AddFrame(f Frame) (Frame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[f.UserID]; !ok {
		return Frame{}, ErrNotFound
	}
	if _, ok := s.st.Titles[f.TitleID]; !ok {
		return Frame{}, ErrBadRef
	}
	n := 0
	for _, x := range s.st.Frames {
		if x.UserID == f.UserID {
			n++
		}
	}
	if n >= MaxFramesPerUser {
		return Frame{}, ErrTooMany
	}
	f.ID, f.Created = s.maxID[opFrame]+1, s.now().UTC()
	return f, s.commit(opFrame, &f)
}

func (s *Store) FrameByID(id int64) (Frame, bool) { return get(s, s.st.Frames, id) }

// RecentFrames lists a member's frames, newest first.
func (s *Store) RecentFrames(uid int64, n int) []Frame {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Frame
	for _, f := range s.st.Frames {
		if f.UserID == uid {
			out = append(out, *f)
		}
	}
	slices.SortFunc(out, func(a, b Frame) int { return int(b.ID - a.ID) })
	return out[:min(n, len(out))]
}

// FrameUsed reports whether a published post or quote shows the frame.
func (s *Store) FrameUsed(id int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.st.PagePosts {
		if p.Status == PubPublished && p.Illus != nil && p.Illus.Frame == id {
			return true
		}
	}
	for _, q := range s.st.Quotes {
		if q.Status == PubPublished && q.At.Frame == id {
			return true
		}
	}
	return false
}

func sortedFrames(m map[int64]*Frame) []*Frame {
	out := make([]*Frame, 0, len(m))
	for _, f := range m {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b *Frame) int { return int(a.ID - b.ID) })
	return out
}
