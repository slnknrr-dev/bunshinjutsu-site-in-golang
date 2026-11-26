// Reference-data history: RefRev records and CommitRef, the atomic
// "entity + revision" write used by web/refedit.go (REFEDIT_RND §1, §4).
package store

import (
	"encoding/json"
	"slices"
	"time"
)

// Reference entity kinds (RefRev.Entity).
const (
	RefPerson    = "person"
	RefStudio    = "studio"
	RefCharacter = "character"
	RefDub       = "dub"
	RefCredits   = "credits"
)

// RefRev is one change of a reference entity. Snapshots are JSON because the
// entity type depends on Entity; Kind and Status reuse the Rev* constants.
type RefRev struct {
	ID          int64           `json:"id"`
	Entity      string          `json:"entity"`
	Key         string          `json:"key"`                // slug or ID; "" for a pending dub create
	TitleID     int64           `json:"title_id,omitempty"` // owner setting of characters, dubs, credits
	UserID      int64           `json:"user_id"`
	Kind        string          `json:"kind"`
	Status      string          `json:"status"`
	Summary     string          `json:"summary,omitempty"`
	Fields      []string        `json:"fields"`
	Before      json.RawMessage `json:"before,omitempty"`
	After       json.RawMessage `json:"after"`
	BaseVersion int             `json:"base_version"`
	UndoOf      int64           `json:"undo_of,omitempty"`
	Created     time.Time       `json:"created"`
	ModBy       int64           `json:"mod_by,omitempty"`
	ModAt       time.Time       `json:"mod_at,omitzero"`
	ModNote     string          `json:"mod_note,omitempty"`
}

const (
	opRefEdit = "refedit"
	opRefRev  = "refrev"
)

// refEditEvent carries an entity and its revision in one journal line.
type refEditEvent struct {
	Entity string          `json:"entity,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Rev    *RefRev         `json:"rev"`
}

var refOps = map[string]string{
	RefPerson: opPerson, RefStudio: opStudio, RefCharacter: opCharacter, RefDub: opDub, RefCredits: opCredits,
}

// CommitRef atomically stores a reference entity (optional) with a revision.
//
//   - entity == nil: only the revision is stored (a pending suggestion or a rejection);
//     r.Entity, r.Key and r.TitleID must be set by the caller.
//   - r.Kind == RevCreate: the entity must not exist yet; a Dub with ID 0 gets
//     the next ID. r.After is set to the stored snapshot.
//   - otherwise the stored entity must still have Version == expectVersion.
//
// entity is a pointer to Person, Studio, Character, Dub or Credits; the caller
// sets its new Version. A revision with ID 0 is new; a non-zero ID
// updates an existing one (moderation).
func (s *Store) CommitRef(entity any, expectVersion int, r RefRev) (RefRev, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev := refEditEvent{}
	if entity != nil {
		e, ok := entity.(refEntity)
		if !ok {
			return RefRev{}, ErrBadRef
		}
		if d, ok := e.(*Dub); ok && d.ID == 0 {
			d.ID = s.maxID[opDub] + 1
		}
		kind, key := e.refKind(), e.refKey()
		cur, exists := s.refVersionOf(kind, key)
		switch {
		case r.Kind == RevCreate && exists:
			return RefRev{}, ErrConflict
		case r.Kind != RevCreate && !exists:
			return RefRev{}, ErrNotFound
		case r.Kind != RevCreate && cur != expectVersion:
			return RefRev{}, ErrStale
		}
		if err := s.checkRef(e); err != nil {
			return RefRev{}, err
		}
		data, err := json.Marshal(e)
		if err != nil {
			return RefRev{}, err
		}
		r.Entity, r.Key = kind, key
		if r.Kind == RevCreate {
			r.After = data
		}
		ev.Entity, ev.Data = kind, data
	} else if _, ok := refOps[r.Entity]; !ok {
		return RefRev{}, ErrBadRef
	}
	if r.ID == 0 {
		r.ID = s.maxID[opRefRev] + 1
		if r.Created.IsZero() {
			r.Created = s.now().UTC()
		}
	} else if _, ok := s.st.RefRevs[r.ID]; !ok {
		return RefRev{}, ErrNotFound
	}
	ev.Rev = &r
	return r, s.commit(opRefEdit, ev)
}

// applyRefEdit replays a refedit event. Caller holds s.mu.
func (s *Store) applyRefEdit(data json.RawMessage) error {
	var v refEditEvent
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.Entity != "" {
		op := refOps[v.Entity]
		if err := decodeRef(s, op, v.Data); err != nil {
			return err
		}
	}
	if v.Rev != nil {
		s.applyPut(opRefRev, v.Rev)
	}
	return nil
}

// decodeRef decodes one reference entity by its op and applies it.
func decodeRef(s *Store, op string, data json.RawMessage) error {
	var v any
	switch op {
	case opPerson:
		v = new(Person)
	case opStudio:
		v = new(Studio)
	case opCharacter:
		v = new(Character)
	case opDub:
		v = new(Dub)
	case opCredits:
		v = new(Credits)
	default:
		return ErrBadRef
	}
	if err := json.Unmarshal(data, v); err != nil {
		return err
	}
	s.applyPut(op, v)
	return nil
}

// RefExists reports whether an entity of a kind is stored.
func (s *Store) RefExists(kind, key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.refVersionOf(kind, key)
	return ok
}

// ---------- reads ----------

func (s *Store) RefRevByID(id int64) (RefRev, bool) { return get(s, s.st.RefRevs, id) }

// RefRevsOf lists the history of one entity, newest first. For a dub, pending
// creates (no key yet) of the same title are not included.
func (s *Store) RefRevsOf(entity, key string) []RefRev {
	return list(s, s.st.RefRevs, func(r *RefRev) bool { return r.Entity == entity && r.Key == key },
		func(a, b *RefRev) int { return int(b.ID - a.ID) })
}

// RefRevsOfTitle lists revisions of a setting's characters, dubs and credits, newest first.
func (s *Store) RefRevsOfTitle(titleID int64) []RefRev {
	return list(s, s.st.RefRevs, func(r *RefRev) bool { return r.TitleID == titleID },
		func(a, b *RefRev) int { return int(b.ID - a.ID) })
}

// PendingRefRevs is the moderation queue for reference data, oldest first.
func (s *Store) PendingRefRevs() []RefRev {
	out := list(s, s.st.RefRevs, func(r *RefRev) bool { return r.Status == RevPending },
		func(a, b *RefRev) int { return int(a.ID - b.ID) })
	return slices.Clip(out)
}
