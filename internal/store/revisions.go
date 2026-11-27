package store

import (
	"errors"
	"slices"
	"strconv"
)

// ErrStale means the title changed since the caller read it.
var ErrStale = errors.New("store: title changed meanwhile")

// CommitEdit atomically stores a title (optional) together with a revision.
//
//   - t == nil: only the revision is stored (e.g. a pending suggestion).
//   - t.ID == 0: a new title; it gets the next ID and, if t.Slug is empty,
//     the slug "<id>-<slugBase>".
//   - otherwise the stored title must still have Version == expectVersion.
//
// A revision with ID 0 is new; a non-zero ID updates an existing one
// (approving a pending edit changes the title and the revision in one step).
func (s *Store) CommitEdit(t *Title, expectVersion int, r Revision, slugBase string) (Title, Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Title
	if t != nil {
		out = *t
		if out.ID == 0 {
			out.ID = s.maxID[opTitle] + 1
			if out.Slug == "" {
				out.Slug = strconv.FormatInt(out.ID, 10) + "-" + slugBase
			}
		} else {
			cur, ok := s.st.Titles[out.ID]
			if !ok {
				return Title{}, Revision{}, ErrNotFound
			}
			if cur.Version != expectVersion {
				return Title{}, Revision{}, ErrStale
			}
			s.keepRating(&out)
		}
		if id, ok := s.bySlug[out.Slug]; ok && id != out.ID {
			return Title{}, Revision{}, ErrConflict
		}
		r.TitleID = out.ID
		if r.Kind == RevCreate {
			r.After = out // the snapshot with the assigned ID and slug
		}
	}
	if _, ok := s.st.Titles[r.TitleID]; !ok && t == nil {
		return Title{}, Revision{}, ErrNotFound // a revision must point at an existing title
	}
	if r.ID == 0 {
		r.ID = s.maxID[opRevision] + 1
		if r.Created.IsZero() {
			r.Created = s.now().UTC()
		}
	} else if _, ok := s.st.Revisions[r.ID]; !ok {
		return Title{}, Revision{}, ErrNotFound
	}
	ev := editEvent{Revision: &r}
	if t != nil {
		ev.Title = &out
	}
	if err := s.commit(opEdit, ev); err != nil {
		return Title{}, Revision{}, err
	}
	return out, r, nil
}

func (s *Store) RevisionByID(id int64) (Revision, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.st.Revisions[id]
	if !ok {
		return Revision{}, false
	}
	return *r, true
}

// RevisionsOf lists a title's revisions, newest first.
func (s *Store) RevisionsOf(titleID int64) []Revision {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Revision
	for _, r := range s.st.Revisions {
		if r.TitleID == titleID {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(a, b Revision) int { return int(b.ID - a.ID) })
	return out
}

// PendingRevisions is the edit moderation queue, oldest first.
func (s *Store) PendingRevisions() []Revision {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Revision
	for _, r := range s.st.Revisions {
		if r.Status == RevPending {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(a, b Revision) int { return int(a.ID - b.ID) })
	return out
}
