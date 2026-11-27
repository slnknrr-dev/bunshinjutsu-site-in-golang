// Uploads: files sent for a title's part and their way through moderation and the transcoder (VIDEO_RND §2).
package store

import (
	"slices"
	"time"
)

const opUpload = "upload"

// Upload kinds.
const (
	UploadVideo = "video"
	UploadDub   = "dub"
	UploadSubs  = "subs"
)

// Upload statuses: pending → queued → working → done | failed; pending → rejected;
// a lazy video waits in "lazy" for its first view, then goes back to queued (VIDEO_RND §4).
const (
	UpPending  = "pending"
	UpQueued   = "queued"
	UpWorking  = "working"
	UpDone     = "done"
	UpFailed   = "failed"
	UpRejected = "rejected"
	UpLazy     = "lazy"
)

type Upload struct {
	ID      int64     `json:"id"`
	TitleID int64     `json:"title_id"`
	S       int       `json:"s,omitempty"` // 0 for a film
	E       int       `json:"e,omitempty"`
	UserID  int64     `json:"user_id"`
	Kind    string    `json:"kind"`
	Dub     int64     `json:"dub,omitempty"`  // Dub ID for a dub track
	Lang    string    `json:"lang,omitempty"` // subtitles
	Label   string    `json:"label,omitempty"`
	Forced  bool      `json:"forced,omitempty"`
	File    string    `json:"file"` // source name under <root>/uploads/<id>/
	Size    int64     `json:"size"`
	Status  string    `json:"status"`
	Error   string    `json:"error,omitempty"`
	Pending []int     `json:"pending_heights,omitempty"` // qualities deferred by -lazy
	Created time.Time `json:"created"`
	Done    time.Time `json:"done,omitempty"`
	ModBy   int64     `json:"mod_by,omitempty"`
	ModNote string    `json:"mod_note,omitempty"`
}

func (s *Store) applyUpload(x *Upload) {
	s.st.Uploads[x.ID] = x
	s.bump(opUpload, x.ID)
}

// AddUpload stores a new upload of an existing user for an existing title.
func (s *Store) AddUpload(u Upload) (Upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[u.UserID]; !ok {
		return Upload{}, ErrNotFound
	}
	if _, ok := s.st.Titles[u.TitleID]; !ok {
		return Upload{}, ErrBadRef
	}
	if u.Kind == UploadDub {
		if d, ok := s.st.Dubs[u.Dub]; !ok || d.TitleID != u.TitleID {
			return Upload{}, ErrBadRef
		}
	}
	u.ID, u.Created = s.maxID[opUpload]+1, s.now().UTC()
	return u, s.commit(opUpload, &u)
}

// NextUploadID is the ID AddUpload will give: the source is written to its folder first.
func (s *Store) NextUploadID() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxID[opUpload] + 1
}

func (s *Store) UploadByID(id int64) (Upload, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.st.Uploads[id]
	if !ok {
		return Upload{}, false
	}
	return *u, true
}

// UpdateUpload applies f to a stored upload under the lock and writes the result.
func (s *Store) UpdateUpload(id int64, f func(u *Upload) error) (Upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.Uploads[id]
	if !ok {
		return Upload{}, ErrNotFound
	}
	u := *old
	u.Pending = slices.Clone(old.Pending)
	if err := f(&u); err != nil {
		return Upload{}, err
	}
	if u.Status == UpDone && u.Done.IsZero() {
		u.Done = s.now().UTC()
	}
	return u, s.commit(opUpload, &u)
}

// Uploads lists uploads, newest first; status "" means all.
func (s *Store) Uploads(status string) []Upload {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Upload
	for _, u := range s.st.Uploads {
		if status == "" || u.Status == status {
			out = append(out, *u)
		}
	}
	slices.SortFunc(out, func(a, b Upload) int { return int(b.ID - a.ID) })
	return out
}

// NextQueued is the oldest queued upload.
func (s *Store) NextQueued() (Upload, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *Upload
	for _, u := range s.st.Uploads {
		if u.Status == UpQueued && (best == nil || u.ID < best.ID) {
			best = u
		}
	}
	if best == nil {
		return Upload{}, false
	}
	return *best, true
}

func sortedUploads(m map[int64]*Upload) []*Upload {
	out := make([]*Upload, 0, len(m))
	for _, u := range m {
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b *Upload) int { return int(a.ID - b.ID) })
	return out
}
