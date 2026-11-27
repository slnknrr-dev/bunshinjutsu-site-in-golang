// Quotes of people: a line, the title and the moment it is said (PERSONA_RND §4).
package store

import (
	"slices"
	"time"
)

const opQuote = "quote"

type Quote struct {
	ID      int64     `json:"id"`
	Person  string    `json:"person"` // slug
	UserID  int64     `json:"user_id"`
	Text    string    `json:"text"`
	At      Moment    `json:"at"` // TitleID is required
	Status  string    `json:"status"`
	Created time.Time `json:"created"`
	ModBy   int64     `json:"mod_by,omitempty"`
	ModNote string    `json:"mod_note,omitempty"`
}

func (s *Store) applyQuote(x *Quote) {
	if _, ok := s.st.Quotes[x.ID]; !ok {
		s.quotesOf[x.Person] = append(s.quotesOf[x.Person], x.ID)
	}
	s.st.Quotes[x.ID] = x
	s.bump(opQuote, x.ID)
}

// AddQuote stores a quote of an existing person from an existing title.
func (s *Store) AddQuote(q Quote) (Quote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Users[q.UserID]; !ok {
		return Quote{}, ErrNotFound
	}
	if _, ok := s.st.People[q.Person]; !ok {
		return Quote{}, ErrBadRef
	}
	if _, ok := s.st.Titles[q.At.TitleID]; !ok {
		return Quote{}, ErrBadRef
	}
	q.ID, q.Created = s.maxID[opQuote]+1, s.now().UTC()
	return q, s.commit(opQuote, &q)
}

func (s *Store) QuoteByID(id int64) (Quote, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q, ok := s.st.Quotes[id]
	if !ok {
		return Quote{}, false
	}
	return *q, true
}

func (s *Store) SetQuoteStatus(id int64, status string, by int64, note string) (Quote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.Quotes[id]
	if !ok {
		return Quote{}, ErrNotFound
	}
	q := *old
	q.Status, q.ModBy, q.ModNote = status, by, note
	return q, s.commit(opQuote, &q)
}

// Quotes lists a person's quotes newest first, by the same rules as PagePosts.
func (s *Store) Quotes(person string, viewer int64, all bool) []Quote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.quotesOf[person]
	var out []Quote
	for i := len(ids) - 1; i >= 0; i-- {
		q := s.st.Quotes[ids[i]]
		if q.Status == PubPublished || all || (viewer != 0 && q.UserID == viewer) {
			out = append(out, *q)
		}
	}
	return out
}

func (s *Store) PendingQuotes() []Quote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Quote
	for _, q := range s.st.Quotes {
		if q.Status == PubPending {
			out = append(out, *q)
		}
	}
	slices.SortFunc(out, func(a, b Quote) int { return int(a.ID - b.ID) })
	return out
}

func sortedQuotes(m map[int64]*Quote) []*Quote {
	out := make([]*Quote, 0, len(m))
	for _, q := range m {
		out = append(out, q)
	}
	slices.SortFunc(out, func(a, b *Quote) int { return int(a.ID - b.ID) })
	return out
}
