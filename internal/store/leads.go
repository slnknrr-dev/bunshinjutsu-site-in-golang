package store

import (
	"errors"
	"slices"
	"time"
)

const (
	LeadPending  = "pending"  // the application waits for staff
	LeadActive   = "active"   // the user maintains the setting
	LeadRejected = "rejected" // staff declined the application
	LeadLeft     = "left"     // the maintainer stepped down or was removed
)

// Lead is a user's application to maintain ("lead") a setting and, once
// approved, the maintainer role itself. One record per (title, user) pair is
// live at a time; a rejected or left record may be followed by a new one.
type Lead struct {
	ID      int64     `json:"id"`
	TitleID int64     `json:"title_id"`
	UserID  int64     `json:"user_id"`
	Status  string    `json:"status"`
	Note    string    `json:"note,omitempty"` // the applicant's motivation
	Created time.Time `json:"created"`
	ModBy   int64     `json:"mod_by,omitempty"`
	ModAt   time.Time `json:"mod_at,omitzero"`
	ModNote string    `json:"mod_note,omitempty"`
}

// ErrLeadExists means the user already applied for or maintains the setting.
var ErrLeadExists = errors.New("store: lead already exists")

func (l *Lead) live() bool { return l.Status == LeadPending || l.Status == LeadActive }

// ApplyLead files a pending application. Only one live record per pair.
func (s *Store) ApplyLead(l Lead) (Lead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Titles[l.TitleID]; !ok {
		return Lead{}, ErrNotFound
	}
	for _, x := range s.st.Leads {
		if x.TitleID == l.TitleID && x.UserID == l.UserID && x.live() {
			return Lead{}, ErrLeadExists
		}
	}
	l.ID = s.maxID[opLead] + 1
	l.Status = LeadPending
	if l.Created.IsZero() {
		l.Created = s.now().UTC()
	}
	return l, s.commit(opLead, &l)
}

// SetLeadStatus moves a lead along: pending → active | rejected, active → left.
func (s *Store) SetLeadStatus(id int64, status string, by int64, note string) (Lead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.st.Leads[id]
	if !ok {
		return Lead{}, ErrNotFound
	}
	allowed := (x.Status == LeadPending && (status == LeadActive || status == LeadRejected || status == LeadLeft)) ||
		(x.Status == LeadActive && status == LeadLeft)
	if !allowed {
		return Lead{}, ErrStale
	}
	n := *x
	n.Status, n.ModBy, n.ModAt, n.ModNote = status, by, s.now().UTC(), note
	return n, s.commit(opLead, &n)
}

func (s *Store) LeadByID(id int64) (Lead, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	x, ok := s.st.Leads[id]
	if !ok {
		return Lead{}, false
	}
	return *x, true
}

// LeadOf returns the live (pending or active) record of a user for a title.
func (s *Store) LeadOf(titleID, userID int64) (Lead, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, x := range s.st.Leads {
		if x.TitleID == titleID && x.UserID == userID && x.live() {
			return *x, true
		}
	}
	return Lead{}, false
}

// IsLead reports whether the user currently maintains the title.
func (s *Store) IsLead(titleID, userID int64) bool {
	l, ok := s.LeadOf(titleID, userID)
	return ok && l.Status == LeadActive
}

// Leads lists the records of a title with the given status, oldest first
// (status "" = all).
func (s *Store) Leads(titleID int64, status string) []Lead {
	return s.leadsWhere(func(l *Lead) bool {
		return (titleID == 0 || l.TitleID == titleID) && (status == "" || l.Status == status)
	})
}

// PendingLeads is the application queue for staff, oldest first.
func (s *Store) PendingLeads() []Lead { return s.Leads(0, LeadPending) }

// LeadsBy lists the settings a user maintains or applied for.
func (s *Store) LeadsBy(userID int64) []Lead {
	return s.leadsWhere(func(l *Lead) bool { return l.UserID == userID && l.live() })
}

func (s *Store) leadsWhere(ok func(*Lead) bool) []Lead {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Lead
	for _, x := range s.st.Leads {
		if ok(x) {
			out = append(out, *x)
		}
	}
	slices.SortFunc(out, func(a, b Lead) int { return int(a.ID - b.ID) })
	return out
}
