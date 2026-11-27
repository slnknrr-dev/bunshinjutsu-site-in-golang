// Collections: a member's personal or public list of titles (COMMUNITY_RND §4).
package store

import (
	"encoding/json"
	"errors"
	"slices"
	"time"
)

const (
	opCollection    = "collection"
	opCollectionDel = "collection-"

	MaxCollections = 100 // per member
	MaxItems       = 500 // per collection
)

var ErrTooMany = errors.New("store: limit reached")

type Collection struct {
	ID      int64     `json:"id"`
	OwnerID int64     `json:"owner_id"`
	Title   string    `json:"title"`
	Desc    string    `json:"desc,omitempty"`
	Public  bool      `json:"public"`
	Items   []int64   `json:"items"` // title IDs in the order added
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

func (s *Store) applyCollectionDel(data json.RawMessage) error {
	var id int64
	if err := json.Unmarshal(data, &id); err != nil {
		return err
	}
	delete(s.st.Collections, id)
	return nil
}

// SaveCollection creates (ID == 0) or replaces a collection. Items must be
// existing titles, without repeats; limits are MaxCollections and MaxItems.
func (s *Store) SaveCollection(c Collection) (Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[c.OwnerID]; !ok {
		return Collection{}, ErrNotFound
	}
	if len(c.Items) > MaxItems {
		return Collection{}, ErrTooMany
	}
	seen := map[int64]bool{}
	for _, id := range c.Items {
		if _, ok := s.st.Titles[id]; !ok || seen[id] {
			return Collection{}, ErrBadRef
		}
		seen[id] = true
	}
	now := s.now().UTC()
	if c.ID == 0 {
		n := 0
		for _, x := range s.st.Collections {
			if x.OwnerID == c.OwnerID {
				n++
			}
		}
		if n >= MaxCollections {
			return Collection{}, ErrTooMany
		}
		c.ID, c.Created = s.maxID[opCollection]+1, now
	} else {
		old, ok := s.st.Collections[c.ID]
		if !ok {
			return Collection{}, ErrNotFound
		}
		c.OwnerID, c.Created = old.OwnerID, old.Created // ownership never moves
	}
	c.Updated = now
	if c.Items == nil {
		c.Items = []int64{}
	}
	return c, s.commit(opCollection, &c)
}

func (s *Store) DeleteCollection(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Collections[id]; !ok {
		return ErrNotFound
	}
	return s.commit(opCollectionDel, id)
}

func (s *Store) CollectionByID(id int64) (Collection, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.st.Collections[id]
	if !ok {
		return Collection{}, false
	}
	x := *c
	x.Items = slices.Clone(c.Items)
	return x, true
}

// Collections lists public collections (owner == 0) or all of one owner; newest changes first.
func (s *Store) Collections(owner int64) []Collection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Collection
	for _, c := range s.st.Collections {
		if (owner == 0 && c.Public) || (owner != 0 && c.OwnerID == owner) {
			x := *c
			x.Items = slices.Clone(c.Items)
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b Collection) int {
		if c := b.Updated.Compare(a.Updated); c != 0 {
			return c
		}
		return int(b.ID - a.ID)
	})
	return out
}
