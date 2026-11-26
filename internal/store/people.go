package store

import (
	"cmp"
	"errors"
	"slices"
)

// People, studios, characters, dubs and credits. People, studios and characters
// are keyed by slug (it is also their URL); a filmography is never stored, it is
// derived from Credits, Character.Original and Dub casts.

// Person roles.
const (
	RoleAuthor   = "author"
	RoleDirector = "director"
	RoleWriter   = "writer"
	RoleComposer = "composer"
	RoleProducer = "producer"
	RoleActor    = "actor"
	RoleSeiyu    = "seiyu"
	RoleDubber   = "dubber"
)

var PersonRoles = []string{RoleAuthor, RoleDirector, RoleWriter, RoleComposer, RoleProducer, RoleActor, RoleSeiyu, RoleDubber}

type Person struct {
	Slug    string   `json:"slug"`
	Name    string   `json:"name"`
	Orig    string   `json:"orig"`
	Born    int      `json:"born"`
	Country string   `json:"country"`
	Roles   []string `json:"roles"`
	Bio     string   `json:"bio"`
	Hue     int      `json:"hue"`
}

const (
	StudioAnim = "anim"
	StudioLive = "live"
	StudioDub  = "dub"
)

type Studio struct {
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Founded int    `json:"founded"`
	Country string `json:"country"`
	Hue     int    `json:"hue"`
	Desc    string `json:"desc"`
}

type Character struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	TitleID  int64  `json:"title_id"`
	Desc     string `json:"desc"`
	Hue      int    `json:"hue"`
	Original string `json:"original"` // person slug: actor or seiyu
}

type DubVoice struct {
	Person    string `json:"person"`
	Character string `json:"character"`
}

// Dub is one voice track of a title by a dub studio.
type Dub struct {
	ID      int64      `json:"id"`
	TitleID int64      `json:"title_id"`
	Studio  string     `json:"studio"`
	Kind    string     `json:"kind"` // dub | voiceover
	Cast    []DubVoice `json:"cast"`
}

// Credits are the makers of a title; values are person / studio slugs.
type Credits struct {
	TitleID  int64  `json:"title_id"`
	Author   string `json:"author,omitempty"`
	Director string `json:"director,omitempty"`
	Writer   string `json:"writer,omitempty"`
	Composer string `json:"composer,omitempty"`
	Producer string `json:"producer,omitempty"`
	Studio   string `json:"studio,omitempty"`
}

// ByRole returns the person slug for a maker role ("" if none).
func (c Credits) ByRole(role string) string {
	switch role {
	case RoleAuthor:
		return c.Author
	case RoleDirector:
		return c.Director
	case RoleWriter:
		return c.Writer
	case RoleComposer:
		return c.Composer
	case RoleProducer:
		return c.Producer
	}
	return ""
}

// MakerRoles are the roles stored in Credits, in display order.
var MakerRoles = []string{RoleAuthor, RoleDirector, RoleWriter, RoleComposer, RoleProducer}

var ErrBadRef = errors.New("store: reference to a missing entity")

const (
	opPerson    = "person"
	opStudio    = "studio"
	opCharacter = "character"
	opDub       = "dub"
	opCredits   = "credits"
)

// ---------- writes ----------

func (s *Store) PutPerson(p Person) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Slug == "" {
		return ErrBadRef
	}
	return s.commit(opPerson, &p)
}

func (s *Store) PutStudio(x Studio) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x.Slug == "" {
		return ErrBadRef
	}
	return s.commit(opStudio, &x)
}

func (s *Store) PutCharacter(c Character) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Titles[c.TitleID]; !ok || c.Slug == "" {
		return ErrBadRef
	}
	if _, ok := s.st.People[c.Original]; c.Original != "" && !ok {
		return ErrBadRef
	}
	return s.commit(opCharacter, &c)
}

// PutDub inserts (ID == 0) or replaces a dub track.
func (s *Store) PutDub(d Dub) (Dub, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Titles[d.TitleID]; !ok {
		return Dub{}, ErrBadRef
	}
	if _, ok := s.st.Studios[d.Studio]; !ok {
		return Dub{}, ErrBadRef
	}
	for _, v := range d.Cast {
		_, okP := s.st.People[v.Person]
		c, okC := s.st.Characters[v.Character]
		if !okP || !okC || c.TitleID != d.TitleID {
			return Dub{}, ErrBadRef
		}
	}
	if d.ID == 0 {
		d.ID = s.maxID[opDub] + 1
	} else if _, ok := s.st.Dubs[d.ID]; !ok {
		return Dub{}, ErrNotFound
	}
	return d, s.commit(opDub, &d)
}

func (s *Store) PutCredits(c Credits) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Titles[c.TitleID]; !ok {
		return ErrBadRef
	}
	for _, r := range MakerRoles {
		if p := c.ByRole(r); p != "" {
			if _, ok := s.st.People[p]; !ok {
				return ErrBadRef
			}
		}
	}
	if _, ok := s.st.Studios[c.Studio]; c.Studio != "" && !ok {
		return ErrBadRef
	}
	return s.commit(opCredits, &c)
}

// ---------- reads ----------

func get[K comparable, V any](s *Store, m map[K]*V, k K) (V, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	x, ok := m[k]
	if !ok {
		var zero V
		return zero, false
	}
	return *x, true
}

func list[K comparable, V any](s *Store, m map[K]*V, keep func(*V) bool, order func(a, b *V) int) []V {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ps []*V
	for _, x := range m {
		if keep == nil || keep(x) {
			ps = append(ps, x)
		}
	}
	slices.SortFunc(ps, order)
	out := make([]V, len(ps))
	for i, x := range ps {
		out[i] = *x
	}
	return out
}

func (s *Store) Person(slug string) (Person, bool)       { return get(s, s.st.People, slug) }
func (s *Store) Studio(slug string) (Studio, bool)       { return get(s, s.st.Studios, slug) }
func (s *Store) Character(slug string) (Character, bool) { return get(s, s.st.Characters, slug) }

// CreditsOf returns the makers of a title (zero Credits if none).
func (s *Store) CreditsOf(titleID int64) Credits {
	c, _ := get(s, s.st.Credits, titleID)
	return c
}

func byName[V any](name func(*V) string) func(a, b *V) int {
	return func(a, b *V) int { return cmp.Compare(name(a), name(b)) }
}

func (s *Store) People() []Person {
	return list(s, s.st.People, nil, byName(func(p *Person) string { return p.Name }))
}

func (s *Store) Studios() []Studio {
	return list(s, s.st.Studios, nil, byName(func(x *Studio) string { return x.Name }))
}

func (s *Store) Characters() []Character {
	return list(s, s.st.Characters, nil, func(a, b *Character) int {
		return cmp.Or(cmp.Compare(a.TitleID, b.TitleID), cmp.Compare(a.Slug, b.Slug))
	})
}

// CharactersOf lists the characters of a title in a stable order.
func (s *Store) CharactersOf(titleID int64) []Character {
	return list(s, s.st.Characters, func(c *Character) bool { return c.TitleID == titleID },
		func(a, b *Character) int { return cmp.Compare(a.Slug, b.Slug) })
}

// Dubs lists dub tracks; titleID 0 = all.
func (s *Store) Dubs(titleID int64) []Dub {
	return list(s, s.st.Dubs, func(d *Dub) bool { return titleID == 0 || d.TitleID == titleID },
		func(a, b *Dub) int { return cmp.Compare(a.ID, b.ID) })
}

// AllCredits lists credits of every title.
func (s *Store) AllCredits() []Credits {
	return list(s, s.st.Credits, nil, func(a, b *Credits) int { return cmp.Compare(a.TitleID, b.TitleID) })
}

func (s *Store) PeopleCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.st.People)
}
