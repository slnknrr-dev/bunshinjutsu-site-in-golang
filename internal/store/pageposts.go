// Page posts: thoughts, techniques, references, search queries and texts on
// person and studio pages, written by members (PERSONA_RND §2–§3). Named
// PagePost so as not to clash with the forum Post.
package store

import (
	"slices"
	"time"
)

const opPagePost = "pagepost"

// Statuses shared by page posts and quotes.
const (
	PubPending   = "pending"
	PubPublished = "published"
	PubRejected  = "rejected"
	PubHidden    = "hidden"
)

// Moment points at a place in a title: season / episode (0 for a film) and second.
type Moment struct {
	TitleID int64 `json:"title_id"`
	S       int   `json:"s,omitempty"`
	E       int   `json:"e,omitempty"`
	T       int   `json:"t,omitempty"`
	Frame   int64 `json:"frame,omitempty"` // a captured picture (PERSONA_RND §9)
}

type PagePost struct {
	ID      int64     `json:"id"`
	Owner   string    `json:"owner"` // "p:<slug>" or "s:<slug>"
	UserID  int64     `json:"user_id"`
	Kind    string    `json:"kind"` // thought | technique | ref | query | text
	Text    string    `json:"text"`
	Ref     string    `json:"ref,omitempty"`   // "title:<id>", "person:<slug>", "studio:<slug>", "character:<slug>"
	Query   string    `json:"query,omitempty"` // a search query (BACKLOG §9)
	Illus   *Moment   `json:"illus,omitempty"`
	Status  string    `json:"status"`
	Likes   []int64   `json:"likes,omitempty"`
	Created time.Time `json:"created"`
	ModBy   int64     `json:"mod_by,omitempty"`
	ModNote string    `json:"mod_note,omitempty"`
}

func (s *Store) applyPagePost(x *PagePost) {
	if _, ok := s.st.PagePosts[x.ID]; !ok {
		s.postsOfOwner[x.Owner] = append(s.postsOfOwner[x.Owner], x.ID)
	}
	s.st.PagePosts[x.ID] = x
	s.bump(opPagePost, x.ID)
}

// AddPagePost stores a new post; the caller has checked the owner, the reference and the rights.
func (s *Store) AddPagePost(p PagePost) (PagePost, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[p.UserID]; !ok {
		return PagePost{}, ErrNotFound
	}
	if p.Illus != nil {
		if _, ok := s.st.Titles[p.Illus.TitleID]; !ok {
			return PagePost{}, ErrBadRef
		}
	}
	p.ID, p.Created = s.maxID[opPagePost]+1, s.now().UTC()
	return p, s.commit(opPagePost, &p)
}

func (s *Store) PagePostByID(id int64) (PagePost, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.st.PagePosts[id]
	if !ok {
		return PagePost{}, false
	}
	x := *p
	x.Likes = slices.Clone(p.Likes)
	return x, true
}

// SetPagePostStatus records a moderation decision or hiding.
func (s *Store) SetPagePostStatus(id int64, status string, by int64, note string) (PagePost, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.PagePosts[id]
	if !ok {
		return PagePost{}, ErrNotFound
	}
	p := *old
	p.Status, p.ModBy, p.ModNote = status, by, note
	return p, s.commit(opPagePost, &p)
}

// TogglePostLike marks or unmarks a published post; authors cannot like their own.
func (s *Store) TogglePostLike(id, uid int64) (PagePost, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.PagePosts[id]
	if !ok || old.Status != PubPublished {
		return PagePost{}, ErrNotFound
	}
	if old.UserID == uid {
		return PagePost{}, ErrConflict
	}
	p := *old
	if i := slices.Index(p.Likes, uid); i >= 0 {
		p.Likes = slices.Delete(slices.Clone(p.Likes), i, i+1)
	} else {
		p.Likes = append(slices.Clone(p.Likes), uid)
	}
	return p, s.commit(opPagePost, &p)
}

// PagePosts lists an owner's posts newest first: published ones, the viewer's
// own in any status, everything for staff (all=true).
func (s *Store) PagePosts(owner string, viewer int64, all bool) []PagePost {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.postsOfOwner[owner]
	var out []PagePost
	for i := len(ids) - 1; i >= 0; i-- {
		p := s.st.PagePosts[ids[i]]
		if p.Status == PubPublished || all || (viewer != 0 && p.UserID == viewer) {
			x := *p
			x.Likes = slices.Clone(p.Likes)
			out = append(out, x)
		}
	}
	return out
}

// PendingPagePosts is the moderation queue, oldest first.
func (s *Store) PendingPagePosts() []PagePost {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []PagePost
	for _, p := range s.st.PagePosts {
		if p.Status == PubPending {
			out = append(out, *p)
		}
	}
	slices.SortFunc(out, func(a, b PagePost) int { return int(a.ID - b.ID) })
	return out
}

func sortedPagePosts(m map[int64]*PagePost) []*PagePost {
	out := make([]*PagePost, 0, len(m))
	for _, p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *PagePost) int { return int(a.ID - b.ID) })
	return out
}
