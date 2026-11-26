package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// Maintainers ("ведущие") of a setting: a user with the maintain right applies,
// staff approves, and from then on the user may undo edits of that setting.

const maxLeadNote = 500

// leadInfo is what the setting page shows about maintainers.
type leadInfo struct {
	Names    []string
	State    string // the viewer's own record: "", pending, active
	CanApply bool
}

func (s *Server) leadInfo(v *Viewer, t *store.Title) leadInfo {
	var li leadInfo
	for _, l := range s.st.Leads(t.ID, store.LeadActive) {
		if u, ok := s.st.UserByID(l.UserID); ok {
			li.Names = append(li.Names, u.Login)
		}
	}
	if v.User != nil {
		if l, ok := s.st.LeadOf(t.ID, v.ID()); ok {
			li.State = l.Status
		}
		li.CanApply = li.State == "" && v.Can(perm.Maintain) && !t.Draft
	}
	return li
}

// canUndo: staff everywhere, a maintainer on their own settings.
func (s *Server) canUndo(v *Viewer, t *store.Title) bool {
	if v.User == nil {
		return false
	}
	return v.Can(perm.EditAll) || (v.Can(perm.Maintain) && s.st.IsLead(t.ID, v.ID()))
}

// leadApply handles POST /{kind}/{slug}/lead.
func (s *Server) leadApply(w http.ResponseWriter, r *http.Request, t *store.Title) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+titleURL(*t))
		return
	}
	if !v.Can(perm.Maintain) || t.Draft {
		s.forbidden(w, r, "Вести сеттинги могут доверенные участники и сотрудники.")
		return
	}
	note := trim(strings.TrimSpace(r.PostFormValue("note")), maxLeadNote)
	_, err := s.st.ApplyLead(store.Lead{TitleID: t.ID, UserID: v.ID(), Note: note})
	if err != nil && !errors.Is(err, store.ErrLeadExists) {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, titleURL(*t)+"?m=lead-applied")
}

// leadLeave handles POST /{kind}/{slug}/lead/leave: withdraw an application or step down.
func (s *Server) leadLeave(w http.ResponseWriter, r *http.Request, t *store.Title) {
	v := viewerOf(r)
	if v.User == nil {
		s.forbidden(w, r, "Войдите в аккаунт.")
		return
	}
	msg := "lead-left"
	if l, ok := s.st.LeadOf(t.ID, v.ID()); ok {
		if l.Status == store.LeadPending {
			msg = "lead-withdrawn"
		}
		if _, err := s.st.SetLeadStatus(l.ID, store.LeadLeft, v.ID(), ""); err != nil && !errors.Is(err, store.ErrStale) {
			http.Error(w, "internal error", 500)
			return
		}
	}
	redirect(w, r, titleURL(*t)+"?m="+msg)
}

// ---------- staff ----------

type modLead struct {
	store.Lead
	Login, Href, Title string
}

func (s *Server) leadViews(ls []store.Lead) []modLead {
	out := make([]modLead, 0, len(ls))
	for _, l := range ls {
		u, _ := s.st.UserByID(l.UserID)
		t, _ := s.st.TitleByID(l.TitleID)
		out = append(out, modLead{Lead: l, Login: u.Login, Href: titleURL(t), Title: t.Title})
	}
	return out
}

// adminLead handles POST /admin/leads/{id}: approve / reject / remove.
func (s *Server) adminLead(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	l, ok := s.st.LeadByID(id)
	if !ok {
		s.notFound(w, r)
		return
	}
	var status string
	switch r.PostFormValue("action") {
	case "approve":
		status = store.LeadActive
		// the role may have changed since the application
		if u, ok := s.st.UserByID(l.UserID); !ok || u.Banned || !perm.Can(perm.Role(u.Role), perm.Maintain, 1) {
			s.moderationPage(w, r, v, "Заявку нельзя принять: у пользователя больше нет права вести сеттинги.")
			return
		}
	case "reject":
		status = store.LeadRejected
	case "remove":
		status = store.LeadLeft
	default:
		s.notFound(w, r)
		return
	}
	note := trim(strings.TrimSpace(r.PostFormValue("note")), maxSummary)
	if _, err := s.st.SetLeadStatus(id, status, v.ID(), note); errors.Is(err, store.ErrStale) {
		s.moderationPage(w, r, v, "Заявка уже обработана.")
		return
	} else if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	redirect(w, r, "/admin/moderation?m=saved")
}
