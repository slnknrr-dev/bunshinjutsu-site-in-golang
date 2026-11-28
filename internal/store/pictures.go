// Pictures: a poster and stills of a setting, a photo of a person or a character,
// a studio logo (PICTURES_RND §2). Kept apart from titles so edits never touch them.
package store

import "time"

const opPicture = "picture"

// Picture kinds.
const (
	PicTitle  = "title"
	PicPerson = "person"
	PicChar   = "char"
	PicStudio = "studio"
)

const MaxStills = 6

type Picture struct {
	Kind   string   `json:"kind"`
	Slug   string   `json:"slug"`
	Main   string   `json:"main,omitempty"`   // file name under var/pics
	Stills []string `json:"stills,omitempty"` // titles only
	Credit string   `json:"credit,omitempty"`

	Updated time.Time `json:"updated,omitzero"`
	By      int64     `json:"by,omitempty"`
}

func picKey(kind, slug string) string { return kind + "/" + slug }

// Empty reports a record that holds no file.
func (p Picture) Empty() bool { return p.Main == "" && len(p.Stills) == 0 }

func (s *Store) applyPicture(x *Picture) {
	if s.st.Pictures == nil {
		s.st.Pictures = map[string]*Picture{}
	}
	if x.Empty() {
		delete(s.st.Pictures, picKey(x.Kind, x.Slug))
		return
	}
	s.st.Pictures[picKey(x.Kind, x.Slug)] = x
}

// Picture returns the record of kind/slug (zero value and false if none).
func (s *Store) Picture(kind, slug string) (Picture, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p := s.st.Pictures[picKey(kind, slug)]; p != nil {
		return *p, true
	}
	return Picture{Kind: kind, Slug: slug}, false
}

// PutPicture replaces the record; one without files is removed. by is who saved it.
func (s *Store) PutPicture(x Picture, by int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(x.Stills) > MaxStills {
		x.Stills = x.Stills[:MaxStills]
	}
	x.Updated, x.By = s.now().UTC(), by
	return s.commit(opPicture, &x)
}

// PictureFiles lists every file name in use (for cleanup checks).
func (s *Store) PictureFiles() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string]bool{}
	for _, p := range s.st.Pictures {
		if p.Main != "" {
			out[p.Main] = true
		}
		for _, f := range p.Stills {
			out[f] = true
		}
	}
	return out
}
