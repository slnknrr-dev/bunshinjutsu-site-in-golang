package store

import (
	"errors"
	"slices"
	"strconv"
	"time"
)

// All getters return copies; callers may modify them freely and save with Put*.

// ---------- users ----------

func (s *Store) CreateUser(u User) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byLogin[fold(u.Login)]; ok {
		return User{}, ErrConflict
	}
	if _, ok := s.byEmail[fold(u.Email)]; ok {
		return User{}, ErrConflict
	}
	u.ID = s.maxID[opUser] + 1
	if u.Created.IsZero() {
		u.Created = s.now().UTC()
	}
	return u, s.commit(opUser, &u)
}

var ErrLastAdmin = errors.New("store: the last active administrator")

func (s *Store) PutUser(u User) error { return s.putUser(u, false) }

// PutUserKeepAdmin is PutUser that refuses (ErrLastAdmin) to leave a site that
// has an active administrator without one. The admin panel uses it; the
// command line does not (AUTH_RND §2).
func (s *Store) PutUserKeepAdmin(u User) error { return s.putUser(u, true) }

func (s *Store) putUser(u User, keepAdmin bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.st.Users[u.ID]
	if !ok {
		return ErrNotFound
	}
	if keepAdmin && activeAdmin(old) && !activeAdmin(&u) && s.activeAdmins() == 1 {
		return ErrLastAdmin
	}
	if id, ok := s.byLogin[fold(u.Login)]; ok && id != u.ID {
		return ErrConflict
	}
	if id, ok := s.byEmail[fold(u.Email)]; ok && id != u.ID {
		return ErrConflict
	}
	return s.commit(opUser, &u)
}

func (s *Store) UserByID(id int64) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.st.Users[id]
	if !ok {
		return User{}, false
	}
	return *u, true
}

func (s *Store) userBy(idx map[string]int64, key string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := idx[fold(key)]
	if !ok {
		return User{}, false
	}
	return *s.st.Users[id], true
}

func (s *Store) UserByLogin(login string) (User, bool) { return s.userBy(s.byLogin, login) }
func (s *Store) UserByEmail(email string) (User, bool) { return s.userBy(s.byEmail, email) }

func (s *Store) Users() []User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.st.Users))
	for _, u := range s.st.Users {
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b User) int { return int(a.ID - b.ID) })
	return out
}

// activeAdmin: the admin role and not banned.
func activeAdmin(u *User) bool { return u.Role == "admin" && !u.Banned }

// ActiveAdmins counts administrators who are not banned.
func (s *Store) ActiveAdmins() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeAdmins()
}

func (s *Store) activeAdmins() int {
	n := 0
	for _, u := range s.st.Users {
		if activeAdmin(u) {
			n++
		}
	}
	return n
}

func (s *Store) UserCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.st.Users)
}

// ---------- titles ----------

// PutTitle inserts (ID == 0) or replaces a title. Slugs are unique.
func (s *Store) PutTitle(t Title) (Title, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.bySlug[t.Slug]; ok && id != t.ID {
		return Title{}, ErrConflict
	}
	if t.ID == 0 {
		t.ID = s.maxID[opTitle] + 1
	} else if _, ok := s.st.Titles[t.ID]; !ok {
		return Title{}, ErrNotFound
	}
	s.keepRating(&t)
	return s.rated(&t), s.commit(opTitle, &t)
}

func (s *Store) TitleBySlug(slug string) (Title, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.bySlug[slug]
	if !ok {
		return Title{}, false
	}
	return s.rated(s.st.Titles[id]), true
}

func (s *Store) TitleByID(id int64) (Title, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.st.Titles[id]
	if !ok {
		return Title{}, false
	}
	return s.rated(t), true
}

// TokenValid checks a token without consuming it (to show a form first).
func (s *Store) TokenValid(hash, kind string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.st.Tokens[hash]
	return ok && t.Kind == kind && s.now().Before(t.Expires)
}

func (s *Store) Titles() []Title {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Title, 0, len(s.st.Titles))
	for _, t := range s.st.Titles {
		out = append(out, s.rated(t))
	}
	slices.SortFunc(out, func(a, b Title) int { return int(a.ID - b.ID) })
	return out
}

// RefsGen counts changes of titles, people, studios, characters, dubs and credits (refs)
// and of votes (votes) — what the site's reference cache is built from (BACKLOG §8).
// Sessions, comments, watches and the like move neither.
func (s *Store) RefsGen() (refs, votes int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.refsGen, s.votesGen
}

func (s *Store) TitleCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.st.Titles)
}

// ---------- sessions ----------

func (s *Store) PutSession(x Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commit(opSession, &x)
}

// SessionByHash returns a live (not expired) session.
func (s *Store) SessionByHash(hash string) (Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	x, ok := s.st.Sessions[hash]
	if !ok || s.now().After(x.Expires) {
		return Session{}, false
	}
	return *x, true
}

func (s *Store) DeleteSession(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Sessions[hash]; !ok {
		return nil
	}
	return s.commit(opSessDel, hash)
}

// SessionsOf lists live sessions of a user, newest first.
func (s *Store) SessionsOf(uid int64) []Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Session
	now := s.now()
	for _, x := range s.st.Sessions {
		if x.UserID == uid && now.Before(x.Expires) {
			out = append(out, *x)
		}
	}
	slices.SortFunc(out, func(a, b Session) int { return b.Created.Compare(a.Created) })
	return out
}

// DeleteSessionsOf ends every session of the user except keep (may be "").
func (s *Store) DeleteSessionsOf(uid int64, keep string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, x := range s.st.Sessions {
		if x.UserID == uid && h != keep {
			if err := s.commit(opSessDel, h); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- one-time tokens ----------

func (s *Store) PutToken(t Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commit(opToken, &t)
}

// TakeToken consumes a token: it is deleted whether or not it is still valid.
func (s *Store) TakeToken(hash, kind string) (Token, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.st.Tokens[hash]
	if !ok || t.Kind != kind {
		return Token{}, false, nil
	}
	tok := *t
	if err := s.commit(opTokenDel, hash); err != nil {
		return Token{}, false, err
	}
	if s.now().After(tok.Expires) {
		return Token{}, false, nil
	}
	return tok, true, nil
}

// DeleteTokensOf drops all tokens of a kind for a user (e.g. older reset links).
func (s *Store) DeleteTokensOf(uid int64, kind string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, t := range s.st.Tokens {
		if t.UserID == uid && t.Kind == kind {
			if err := s.commit(opTokenDel, h); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- comments ----------

func (s *Store) AddComment(c Comment) (Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Parent != 0 {
		p, ok := s.st.Comments[c.Parent]
		if !ok || p.Thread != c.Thread {
			return Comment{}, ErrNotFound
		}
		if p.Parent != 0 { // keep threads two levels deep
			c.Parent = p.Parent
		}
	}
	c.ID = s.maxID[opComment] + 1
	if c.Created.IsZero() {
		c.Created = s.now().UTC()
	}
	return c, s.commit(opComment, &c)
}

func (s *Store) CommentByID(id int64) (Comment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.st.Comments[id]
	if !ok {
		return Comment{}, false
	}
	return *c, true
}

func (s *Store) SetCommentStatus(id int64, status string, by int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.st.Comments[id]
	if !ok {
		return ErrNotFound
	}
	n := *c
	n.Status, n.ModBy = status, by
	return s.commit(opComment, &n)
}

// Thread returns published comments plus the viewer's own pending ones
// (viewer 0 = guest), oldest first. Staff (all=true) sees every pending one.
func (s *Store) Thread(thread string, viewer int64, all bool) []Comment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Comment
	for _, c := range s.st.Comments {
		if c.Thread != thread {
			continue
		}
		visible := c.Status == CommentPublished ||
			(c.Status == CommentPending && (all || (viewer != 0 && c.UserID == viewer)))
		if visible {
			out = append(out, *c)
		}
	}
	slices.SortFunc(out, func(a, b Comment) int { return int(a.ID - b.ID) })
	return out
}

// Pending lists the moderation queue, oldest first.
func (s *Store) Pending() []Comment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Comment
	for _, c := range s.st.Comments {
		if c.Status == CommentPending {
			out = append(out, *c)
		}
	}
	slices.SortFunc(out, func(a, b Comment) int { return int(a.ID - b.ID) })
	return out
}

// Latest returns the newest published comments across all threads.
func (s *Store) Latest(n int) []Comment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Comment
	for _, c := range s.st.Comments {
		if c.Status == CommentPublished {
			out = append(out, *c)
		}
	}
	slices.SortFunc(out, func(a, b Comment) int { return int(b.ID - a.ID) })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// CommentsBy counts a user's comments by status.
func (s *Store) CommentsBy(uid int64) map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := map[string]int{}
	for _, c := range s.st.Comments {
		if c.UserID == uid {
			m[c.Status]++
		}
	}
	return m
}

// Now exposes the store clock (handy for tests that share it).
func (s *Store) Now() time.Time { return s.now() }

// ThreadKey builds a comment thread key for a title / season / episode.
func ThreadKey(titleID int64, season, episode int) string {
	k := "t" + strconv.FormatInt(titleID, 10)
	if season > 0 {
		k += "s" + strconv.Itoa(season)
	}
	if episode > 0 {
		k += "e" + strconv.Itoa(episode)
	}
	return k
}
