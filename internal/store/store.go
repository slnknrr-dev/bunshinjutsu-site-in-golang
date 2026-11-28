// Package store is a small self-written persistence layer: the whole state lives
// in memory, every mutation is appended to a JSON-lines journal (fsync'ed) and
// periodically folded into a snapshot. On start-up the snapshot is loaded and
// the journal tail is replayed. A torn last line (crash mid-write) is dropped.
//
// Layout of the data directory:
//
//	snapshot.json   full state as of snapshot.seq
//	journal.log     events with seq > snapshot.seq, one JSON object per line
package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	snapshotFile = "snapshot.json"
	journalFile  = "journal.log"
	lockFileName = "lock"
	// compact the journal into a snapshot once it holds this many events
	compactAfter = 5000
)

var ErrNotFound = errors.New("store: not found")
var ErrConflict = errors.New("store: already exists")

// ErrLocked: another process (a running serve, a command) holds the base (AUTH_RND §2).
var ErrLocked = errors.New("store: the base is in use by another process")

type state struct {
	Seq       int64               `json:"seq"`
	Users     map[int64]*User     `json:"users"`
	Titles    map[int64]*Title    `json:"titles"`
	Sessions  map[string]*Session `json:"sessions"`
	Tokens    map[string]*Token   `json:"tokens"`
	Comments  map[int64]*Comment  `json:"comments"`
	Revisions map[int64]*Revision `json:"revisions"`
	Leads     map[int64]*Lead     `json:"leads"`

	People     map[string]*Person    `json:"people"`
	Studios    map[string]*Studio    `json:"studios"`
	Characters map[string]*Character `json:"characters"`
	Dubs       map[int64]*Dub        `json:"dubs"`
	Credits    map[int64]*Credits    `json:"credits"`
	RefRevs    map[int64]*RefRev     `json:"ref_revs"`

	Votes       map[string]*Vote        `json:"votes"`
	Reviews     map[int64]*Review       `json:"reviews"`
	Collections map[int64]*Collection   `json:"collections"`
	Sections    map[int64]*ForumSection `json:"sections"`
	Topics      map[int64]*Topic        `json:"topics"`
	Posts       map[int64]*Post         `json:"posts"`
	Follows     map[string]*Follow      `json:"follows"`
	Notifs      map[int64]*Notification `json:"notifs"`
	NotifReads  map[int64]*NotifRead    `json:"notif_reads"`
	PagePosts   map[int64]*PagePost     `json:"page_posts"`
	Quotes      map[int64]*Quote        `json:"quotes"`
	Uploads     map[int64]*Upload       `json:"uploads"`
	Awards      map[string]*Award       `json:"awards"`
	Timed       map[int64]*TimedAch     `json:"timed"`
	Watches     map[string]*Watch       `json:"watches"`
	Frames      map[int64]*Frame        `json:"frames"`
	Site        *Site                   `json:"site,omitempty"`
	Pictures    map[string]*Picture     `json:"pictures,omitempty"`
}

func newState() *state {
	return &state{
		Users:       map[int64]*User{},
		Titles:      map[int64]*Title{},
		Sessions:    map[string]*Session{},
		Tokens:      map[string]*Token{},
		Comments:    map[int64]*Comment{},
		Revisions:   map[int64]*Revision{},
		Leads:       map[int64]*Lead{},
		People:      map[string]*Person{},
		Studios:     map[string]*Studio{},
		Characters:  map[string]*Character{},
		Dubs:        map[int64]*Dub{},
		Credits:     map[int64]*Credits{},
		RefRevs:     map[int64]*RefRev{},
		Votes:       map[string]*Vote{},
		Reviews:     map[int64]*Review{},
		Collections: map[int64]*Collection{},
		Sections:    map[int64]*ForumSection{},
		Topics:      map[int64]*Topic{},
		Posts:       map[int64]*Post{},
		Follows:     map[string]*Follow{},
		Notifs:      map[int64]*Notification{},
		NotifReads:  map[int64]*NotifRead{},
		PagePosts:   map[int64]*PagePost{},
		Quotes:      map[int64]*Quote{},
		Uploads:     map[int64]*Upload{},
		Awards:      map[string]*Award{},
		Timed:       map[int64]*TimedAch{},
		Watches:     map[string]*Watch{},
		Frames:      map[int64]*Frame{},
	}
}

type event struct {
	Seq  int64           `json:"seq"`
	At   time.Time       `json:"at"`
	Op   string          `json:"op"`
	Data json.RawMessage `json:"data"`
}

// Event ops. "x" upserts an entity, "x-" deletes by key.
const (
	opUser     = "user"
	opTitle    = "title"
	opSession  = "session"
	opSessDel  = "session-"
	opToken    = "token"
	opTokenDel = "token-"
	opComment  = "comment"
	opRevision = "revision"
	opLead     = "lead"
	// opEdit carries a title and its revision together: one journal line, so a
	// crash can never leave a changed title without its history entry.
	opEdit = "edit"
)

type editEvent struct {
	Title    *Title    `json:"title,omitempty"`
	Revision *Revision `json:"revision"`
}

type Store struct {
	dir  string
	sync bool // fsync every append (off in tests)

	mu      sync.RWMutex
	st      *state
	journal *os.File
	lock    *os.File // held while open: one process per base
	pending int      // events in journal since last snapshot

	// indexes, rebuilt incrementally in apply
	byLogin      map[string]int64
	byEmail      map[string]int64
	bySlug       map[string]int64
	maxID        map[string]int64
	votes        map[int64]*voteAgg // per title, derived (COMMUNITY_RND §2)
	reviewBy     map[string]int64   // "uid:tid" -> review ID
	postsOf      map[int64][]int64  // topic -> post IDs in order
	followers    map[string][]int64 // target -> member IDs (FEED_RND §2)
	notifsOf     map[int64][]int64  // member -> notification IDs, oldest first (FEED_RND §4)
	postsOfOwner map[string][]int64 // "p:<slug>" / "s:<slug>" -> page post IDs, oldest first
	quotesOf     map[string][]int64 // person slug -> quote IDs, oldest first
	awardsOf     map[int64][]string // user -> award IDs, oldest first
	refsGen      int64              // see RefsGen
	votesGen     int64

	now func() time.Time
}

type Options struct {
	NoSync bool             // skip fsync (tests)
	Now    func() time.Time // clock override (tests)
}

// Open loads (or creates) a store in dir.
func Open(dir string, o Options) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dir: dir, sync: !o.NoSync, st: newState(),
		byLogin: map[string]int64{}, byEmail: map[string]int64{}, bySlug: map[string]int64{}, maxID: map[string]int64{},
		votes: map[int64]*voteAgg{}, reviewBy: map[string]int64{}, postsOf: map[int64][]int64{}, followers: map[string][]int64{}, notifsOf: map[int64][]int64{}, postsOfOwner: map[string][]int64{}, quotesOf: map[string][]int64{}, awardsOf: map[int64][]string{},
		now: o.Now,
	}
	if s.now == nil {
		s.now = time.Now
	}
	lf, err := os.OpenFile(filepath.Join(dir, lockFileName), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := lockFile(lf); err != nil {
		lf.Close()
		return nil, err
	}
	s.lock = lf
	if err := s.open(); err != nil {
		lf.Close() // closing the handle releases the lock
		return nil, err
	}
	return s, nil
}

func (s *Store) open() error {
	if err := s.loadSnapshot(); err != nil {
		return err
	}
	if err := s.replay(); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, journalFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	s.journal = f
	if s.pending >= compactAfter {
		return s.Compact()
	}
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.journal == nil {
		return nil
	}
	err := s.journal.Close()
	s.journal = nil
	s.lock.Close()
	return err
}

func (s *Store) loadSnapshot() error {
	b, err := os.ReadFile(filepath.Join(s.dir, snapshotFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st := newState()
	if err := json.Unmarshal(b, st); err != nil {
		return fmt.Errorf("store: bad snapshot: %w", err)
	}
	s.st = newState()
	s.st.Seq = st.Seq
	// re-apply through the same code path so indexes are built
	for _, u := range st.Users {
		s.applyPut(opUser, u)
	}
	for _, t := range st.Titles {
		s.applyPut(opTitle, t)
	}
	for _, x := range st.Sessions {
		s.applyPut(opSession, x)
	}
	for _, x := range st.Tokens {
		s.applyPut(opToken, x)
	}
	for _, c := range st.Comments {
		s.applyPut(opComment, c)
	}
	for _, x := range st.People {
		s.applyPut(opPerson, x)
	}
	for _, x := range st.Studios {
		s.applyPut(opStudio, x)
	}
	for _, x := range st.Characters {
		s.applyPut(opCharacter, x)
	}
	for _, x := range st.Dubs {
		s.applyPut(opDub, x)
	}
	for _, x := range st.Credits {
		s.applyPut(opCredits, x)
	}
	for _, x := range st.RefRevs {
		s.applyPut(opRefRev, x)
	}
	for _, x := range st.Votes {
		s.applyPut(opVote, x)
	}
	for _, x := range st.Reviews {
		s.applyPut(opReview, x)
	}
	for _, x := range st.Collections {
		s.applyPut(opCollection, x)
	}
	for _, x := range st.Sections {
		s.applyPut(opSection, x)
	}
	for _, x := range st.Topics {
		s.applyPut(opTopic, x)
	}
	for _, x := range sortedPosts(st.Posts) { // in ID order, so post lists keep it
		s.applyPut(opPost, x)
	}
	for _, x := range sortedFollows(st.Follows) {
		s.applyPut(opFollow, x)
	}
	for _, x := range sortedNotifs(st.Notifs) {
		s.applyPut(opNotif, x)
	}
	for uid, r := range st.NotifReads {
		s.st.NotifReads[uid] = r
	}
	for _, x := range sortedPagePosts(st.PagePosts) {
		s.applyPut(opPagePost, x)
	}
	for _, x := range sortedQuotes(st.Quotes) {
		s.applyPut(opQuote, x)
	}
	for _, x := range sortedUploads(st.Uploads) {
		s.applyPut(opUpload, x)
	}
	for _, x := range sortedAwards(st.Awards) { // by time, so a member's list keeps it
		s.applyPut(opAward, x)
	}
	for _, x := range sortedTimed(st.Timed) {
		s.applyPut(opTimed, x)
	}
	for _, x := range st.Watches {
		s.applyPut(opWatch, x)
	}
	for _, x := range sortedFrames(st.Frames) {
		s.applyPut(opFrame, x)
	}
	if st.Site != nil {
		s.applyPut(opSite, st.Site)
	}
	for _, x := range st.Pictures {
		s.applyPut(opPicture, x)
	}
	for _, l := range st.Leads {
		s.applyPut(opLead, l)
	}
	for _, r := range st.Revisions {
		s.applyPut(opRevision, r)
	}
	return nil
}

func (s *Store) replay() error {
	path := filepath.Join(s.dir, journalFile)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	var off int64
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			complete := line[len(line)-1] == '\n'
			ev, perr := decodeEvent(line)
			if perr != nil || !complete {
				// A broken line is only acceptable as the very last one (torn write).
				if _, peek := r.Peek(1); peek == io.EOF {
					f.Close()
					if terr := os.Truncate(path, off); terr != nil {
						return terr
					}
					return nil
				}
				return fmt.Errorf("store: journal corrupted at byte %d: %v", off, perr)
			}
			if ev.Seq > s.st.Seq {
				if err := s.apply(ev); err != nil {
					return err
				}
				s.pending++
			}
			off += int64(len(line))
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func decodeEvent(line []byte) (event, error) {
	var ev event
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return ev, errors.New("empty line")
	}
	err := json.Unmarshal(line, &ev)
	return ev, err
}

func (s *Store) apply(ev event) error {
	s.st.Seq = ev.Seq
	switch ev.Op {
	case opUser:
		var v User
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opUser, &v)
	case opTitle:
		var v Title
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opTitle, &v)
	case opSession:
		var v Session
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opSession, &v)
	case opToken:
		var v Token
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opToken, &v)
	case opComment:
		var v Comment
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opComment, &v)
	case opRevision:
		var v Revision
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opRevision, &v)
	case opLead:
		var v Lead
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		s.applyPut(opLead, &v)
	case opPerson:
		return decodePut[Person](s, ev)
	case opStudio:
		return decodePut[Studio](s, ev)
	case opCharacter:
		return decodePut[Character](s, ev)
	case opDub:
		return decodePut[Dub](s, ev)
	case opCredits:
		return decodePut[Credits](s, ev)
	case opRefEdit:
		return s.applyRefEdit(ev.Data)
	case opVote:
		return decodePut[Vote](s, ev)
	case opReview:
		return decodePut[Review](s, ev)
	case opReviewVote:
		return s.applyReviewVote(ev.Data)
	case opCollection:
		return decodePut[Collection](s, ev)
	case opCollectionDel:
		return s.applyCollectionDel(ev.Data)
	case opSection:
		return decodePut[ForumSection](s, ev)
	case opTopic:
		return decodePut[Topic](s, ev)
	case opPost:
		return decodePut[Post](s, ev)
	case opTopicNew:
		return s.applyTopicNew(ev.Data)
	case opFollow:
		return decodePut[Follow](s, ev)
	case opFollowDel:
		return s.applyFollowDel(ev.Data)
	case opNotif:
		return decodePut[Notification](s, ev)
	case opNotifRead:
		return s.applyNotifRead(ev.Data)
	case opPagePost:
		return decodePut[PagePost](s, ev)
	case opQuote:
		return decodePut[Quote](s, ev)
	case opUpload:
		return decodePut[Upload](s, ev)
	case opAward:
		return decodePut[Award](s, ev)
	case opAwardDel:
		return s.applyAwardDel(ev.Data)
	case opTimed:
		return decodePut[TimedAch](s, ev)
	case opTimedDel:
		return s.applyTimedDel(ev.Data)
	case opWatch:
		return decodePut[Watch](s, ev)
	case opFrame:
		return decodePut[Frame](s, ev)
	case opSite:
		return decodePut[Site](s, ev)
	case opPicture:
		return decodePut[Picture](s, ev)
	case opEdit:
		var v editEvent
		if err := json.Unmarshal(ev.Data, &v); err != nil {
			return err
		}
		if v.Title != nil {
			s.applyPut(opTitle, v.Title)
		}
		if v.Revision != nil {
			s.applyPut(opRevision, v.Revision)
		}
	case opSessDel, opTokenDel:
		var key string
		if err := json.Unmarshal(ev.Data, &key); err != nil {
			return err
		}
		if ev.Op == opSessDel {
			delete(s.st.Sessions, key)
		} else {
			delete(s.st.Tokens, key)
		}
	default:
		return fmt.Errorf("store: unknown op %q", ev.Op)
	}
	return nil
}

func decodePut[T any](s *Store, ev event) error {
	v := new(T)
	if err := json.Unmarshal(ev.Data, v); err != nil {
		return err
	}
	s.applyPut(ev.Op, v)
	return nil
}

func (s *Store) bump(kind string, id int64) {
	if id > s.maxID[kind] {
		s.maxID[kind] = id
	}
}

func (s *Store) applyPut(op string, v any) {
	switch v.(type) {
	case *Title, *Person, *Studio, *Character, *Dub, *Credits:
		s.refsGen++
	case *Vote:
		s.votesGen++
	}
	switch x := v.(type) {
	case *User:
		if old, ok := s.st.Users[x.ID]; ok {
			delete(s.byLogin, fold(old.Login))
			delete(s.byEmail, fold(old.Email))
		}
		s.st.Users[x.ID] = x
		s.byLogin[fold(x.Login)] = x.ID
		s.byEmail[fold(x.Email)] = x.ID
		s.bump(opUser, x.ID)
	case *Title:
		if old, ok := s.st.Titles[x.ID]; ok {
			delete(s.bySlug, old.Slug)
		}
		s.st.Titles[x.ID] = x
		s.bySlug[x.Slug] = x.ID
		s.bump(opTitle, x.ID)
	case *Session:
		s.st.Sessions[x.Hash] = x
	case *Token:
		s.st.Tokens[x.Hash] = x
	case *Comment:
		s.st.Comments[x.ID] = x
		s.bump(opComment, x.ID)
	case *Lead:
		s.st.Leads[x.ID] = x
		s.bump(opLead, x.ID)
	case *Person:
		s.st.People[x.Slug] = x
	case *Studio:
		s.st.Studios[x.Slug] = x
	case *Character:
		s.st.Characters[x.Slug] = x
	case *Dub:
		s.st.Dubs[x.ID] = x
		s.bump(opDub, x.ID)
	case *Credits:
		s.st.Credits[x.TitleID] = x
	case *Vote:
		s.applyVote(x)
	case *Review:
		s.applyReview(x)
	case *Collection:
		s.st.Collections[x.ID] = x
		s.bump(opCollection, x.ID)
	case *ForumSection:
		s.st.Sections[x.ID] = x
		s.bump(opSection, x.ID)
	case *Topic:
		s.applyTopic(x)
	case *Post:
		s.applyPost(x)
	case *Follow:
		s.applyFollow(x)
	case *Notification:
		s.applyNotif(x)
	case *PagePost:
		s.applyPagePost(x)
	case *Quote:
		s.applyQuote(x)
	case *Upload:
		s.applyUpload(x)
	case *Award:
		s.applyAward(x)
	case *TimedAch:
		s.applyTimed(x)
	case *Watch:
		s.applyWatch(x)
	case *Frame:
		s.applyFrame(x)
	case *Site:
		s.applySite(x)
	case *Picture:
		s.applyPicture(x)
	case *RefRev:
		s.st.RefRevs[x.ID] = x
		s.bump(opRefRev, x.ID)
	case *Revision:
		s.st.Revisions[x.ID] = x
		s.bump(opRevision, x.ID)
	}
}

// commit appends one event and applies it. Caller holds s.mu (write).
func (s *Store) commit(op string, v any) error {
	if s.journal == nil {
		return errors.New("store: closed")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ev := event{Seq: s.st.Seq + 1, At: s.now().UTC(), Op: op, Data: data}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if _, err := s.journal.Write(line); err != nil {
		return err
	}
	if s.sync {
		if err := s.journal.Sync(); err != nil {
			return err
		}
	}
	s.pending++
	return s.apply(ev)
}

// Compact writes a snapshot of the current state and truncates the journal.
// Expired sessions and tokens are dropped on the way.
func (s *Store) Compact() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, x := range s.st.Sessions {
		if now.After(x.Expires) {
			delete(s.st.Sessions, k)
		}
	}
	for k, x := range s.st.Tokens {
		if now.After(x.Expires) {
			delete(s.st.Tokens, k)
		}
	}
	b, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, snapshotFile+".tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, snapshotFile)); err != nil {
		return err
	}
	// The snapshot covers everything up to st.Seq; replay skips older events,
	// so a crash before the truncate below is harmless.
	if s.journal != nil {
		s.journal.Close()
	}
	j, err := os.OpenFile(filepath.Join(s.dir, journalFile), os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	s.journal = j
	s.pending = 0
	return nil
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
