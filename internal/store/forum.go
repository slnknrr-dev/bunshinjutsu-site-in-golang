// Forum: sections (from the seed) with a minimum view level, topics and posts.
// A new topic and its first post are one event; a topic's last-post time and
// the post lists are derived in apply (COMMUNITY_RND §5).
package store

import (
	"encoding/json"
	"slices"
	"time"
)

const (
	opSection  = "section"
	opTopic    = "topic"
	opPost     = "post"
	opTopicNew = "topicnew" // a topic with its first post
)

type ForumSection struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Desc     string `json:"desc"`
	MinLevel int    `json:"min_level"`
	StaffNew bool   `json:"staff_new,omitempty"` // only staff start topics (announcements)
	Order    int    `json:"order"`
}

type Topic struct {
	ID        int64     `json:"id"`
	SectionID int64     `json:"section_id"`
	UserID    int64     `json:"user_id"`
	Title     string    `json:"title"`
	Pinned    bool      `json:"pinned,omitempty"`
	Closed    bool      `json:"closed,omitempty"`
	Created   time.Time `json:"created"`
	LastAt    time.Time `json:"last_at"` // derived: the newest post
}

type Post struct {
	ID       int64     `json:"id"`
	TopicID  int64     `json:"topic_id"`
	UserID   int64     `json:"user_id"`
	Text     string    `json:"text"`
	Hidden   bool      `json:"hidden,omitempty"`
	HiddenBy int64     `json:"hidden_by,omitempty"`
	Created  time.Time `json:"created"`
}

type topicNewEvent struct {
	Topic *Topic `json:"topic"`
	Post  *Post  `json:"post"`
}

func (s *Store) applyTopic(x *Topic) {
	if old, ok := s.st.Topics[x.ID]; ok && old.LastAt.After(x.LastAt) {
		x.LastAt = old.LastAt
	}
	s.st.Topics[x.ID] = x
	s.bump(opTopic, x.ID)
}

func (s *Store) applyPost(x *Post) {
	if _, ok := s.st.Posts[x.ID]; !ok {
		s.postsOf[x.TopicID] = append(s.postsOf[x.TopicID], x.ID)
		if t, ok := s.st.Topics[x.TopicID]; ok && x.Created.After(t.LastAt) {
			t.LastAt = x.Created
		}
	}
	s.st.Posts[x.ID] = x
	s.bump(opPost, x.ID)
}

func (s *Store) applyTopicNew(data json.RawMessage) error {
	var ev topicNewEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		return err
	}
	s.applyTopic(ev.Topic)
	s.applyPost(ev.Post)
	return nil
}

// PutSection creates (ID == 0) or replaces a forum section.
func (s *Store) PutSection(x ForumSection) (ForumSection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x.ID == 0 {
		x.ID = s.maxID[opSection] + 1
	}
	return x, s.commit(opSection, &x)
}

func (s *Store) Sections() []ForumSection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ForumSection, 0, len(s.st.Sections))
	for _, x := range s.st.Sections {
		out = append(out, *x)
	}
	slices.SortFunc(out, func(a, b ForumSection) int { return a.Order - b.Order })
	return out
}

func (s *Store) SectionByID(id int64) (ForumSection, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	x, ok := s.st.Sections[id]
	if !ok {
		return ForumSection{}, false
	}
	return *x, true
}

// NewTopic writes a topic and its first post in one event.
func (s *Store) NewTopic(t Topic, text string) (Topic, Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Sections[t.SectionID]; !ok {
		return Topic{}, Post{}, ErrNotFound
	}
	if _, ok := s.st.Users[t.UserID]; !ok {
		return Topic{}, Post{}, ErrNotFound
	}
	now := s.now().UTC()
	t.ID, t.Created, t.LastAt = s.maxID[opTopic]+1, now, now
	p := Post{ID: s.maxID[opPost] + 1, TopicID: t.ID, UserID: t.UserID, Text: text, Created: now}
	return t, p, s.commit(opTopicNew, topicNewEvent{Topic: &t, Post: &p})
}

// AddPost replies in an open topic.
func (s *Store) AddPost(p Post) (Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.st.Topics[p.TopicID]
	if !ok {
		return Post{}, ErrNotFound
	}
	if t.Closed {
		return Post{}, ErrConflict
	}
	p.ID, p.Created = s.maxID[opPost]+1, s.now().UTC()
	return p, s.commit(opPost, &p)
}

// PutTopic saves staff changes of a topic (pin, close, title).
func (s *Store) PutTopic(t Topic) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Topics[t.ID]; !ok {
		return ErrNotFound
	}
	return s.commit(opTopic, &t)
}

// SetPostHidden hides or shows a post; by is the staff member.
func (s *Store) SetPostHidden(id int64, hidden bool, by int64) (Post, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.Posts[id]
	if !ok {
		return Post{}, ErrNotFound
	}
	p := *old
	p.Hidden, p.HiddenBy = hidden, by
	if !hidden {
		p.HiddenBy = 0
	}
	return p, s.commit(opPost, &p)
}

func (s *Store) TopicByID(id int64) (Topic, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.st.Topics[id]
	if !ok {
		return Topic{}, false
	}
	return *t, true
}

func (s *Store) PostByID(id int64) (Post, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.st.Posts[id]
	if !ok {
		return Post{}, false
	}
	return *p, true
}

// TopicStat is a topic with its visible post count.
type TopicStat struct {
	Topic
	Posts int
}

// Topics lists a section: pinned first, then by the newest post.
func (s *Store) Topics(section int64) []TopicStat {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []TopicStat
	for _, t := range s.st.Topics {
		if t.SectionID == section {
			out = append(out, TopicStat{*t, s.visiblePosts(t.ID)})
		}
	}
	slices.SortFunc(out, func(a, b TopicStat) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if c := b.LastAt.Compare(a.LastAt); c != 0 {
			return c
		}
		return int(b.ID - a.ID)
	})
	return out
}

func (s *Store) visiblePosts(topic int64) int {
	n := 0
	for _, id := range s.postsOf[topic] {
		if !s.st.Posts[id].Hidden {
			n++
		}
	}
	return n
}

// SectionStats counts topics and visible posts of every section.
func (s *Store) SectionStats() map[int64][2]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[int64][2]int{}
	for _, t := range s.st.Topics {
		c := out[t.SectionID]
		c[0]++
		c[1] += s.visiblePosts(t.ID)
		out[t.SectionID] = c
	}
	return out
}

// Posts returns one page of a topic in order (hidden ones only when all=true
// or written by viewer) and the number of such posts.
func (s *Store) Posts(topic, viewer int64, all bool, offset, limit int) ([]Post, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var shown []Post
	for _, id := range s.postsOf[topic] {
		p := s.st.Posts[id]
		if !p.Hidden || all || (viewer != 0 && p.UserID == viewer) {
			shown = append(shown, *p)
		}
	}
	n := len(shown)
	if offset >= n {
		return nil, n
	}
	return shown[offset:min(n, offset+limit)], n
}

func sortedPosts(m map[int64]*Post) []*Post {
	out := make([]*Post, 0, len(m))
	for _, p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *Post) int { return int(a.ID - b.ID) })
	return out
}

// TopicsBy lists the topics a member started, newest first.
func (s *Store) TopicsBy(uid int64) []Topic {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Topic
	for _, t := range s.st.Topics {
		if t.UserID == uid {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b Topic) int { return int(b.ID - a.ID) })
	return out
}
