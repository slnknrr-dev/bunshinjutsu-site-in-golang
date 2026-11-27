package web

import (
	"errors"
	"net/http"
	"strconv"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

type adminData struct {
	Section  string
	Users    []store.User
	Pending  []modItem
	Revs     []modRev
	Leads    []modLead
	RefRevs  []refRevView
	Reviews  []modReview
	PPosts   []modPagePost
	Quotes   []modQuote
	Uploads  []uploadRow
	Timed    *timedAdmin
	Site     *siteForm
	CanSite  bool
	Active   []modLead
	Error    string
	Status   int // 0 = 200
	Counts   map[string]int
	Roles    []perm.RoleInfo
	Perms    []perm.PermInfo
	Matrix   map[perm.Role]map[string]int
	Presets  []perm.Preset
	CanRoles bool
	SelfID   int64
}

type modItem struct {
	store.Comment
	Login, Href, Title string
}

func (s *Server) requireStaff(w http.ResponseWriter, r *http.Request) *Viewer {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.Path)
		return nil
	}
	if !v.Can(perm.AdminPanel) {
		s.forbidden(w, r, "Админ-панель доступна только сотрудникам.")
		return nil
	}
	return v
}

func (s *Server) adminPage(w http.ResponseWriter, r *http.Request, v *Viewer, section, title string, d *adminData) {
	d.Section, d.CanRoles, d.SelfID, d.CanSite = section, v.Can(perm.ManageRoles), v.ID(), v.Can(perm.SiteSettings)
	d.Roles, d.Perms, d.Matrix, d.Presets = perm.Roles, perm.Perms, perm.Matrix, perm.Presets
	if d.Counts == nil {
		d.Counts = map[string]int{}
	}
	d.Counts["pending"] = len(s.st.Pending()) + len(s.st.PendingRevisions()) + len(s.st.PendingLeads()) + len(s.st.PendingRefRevs()) + len(s.st.PendingReviews()) + len(s.st.PendingPagePosts()) + len(s.st.PendingQuotes()) + len(s.st.Uploads(store.UpPending))
	status := 200
	if d.Status != 0 {
		status = d.Status
	}
	s.render(w, r, status, "admin", Page{Title: title, Active: "admin", Crumbs: []Crumb{{"Админ-панель", "/admin/"}, {Label: title}}, Wide: true, Data: d})
}

func (s *Server) adminOverview(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	d := &adminData{Counts: map[string]int{"users": s.st.UserCount(), "titles": s.st.TitleCount()}}
	for _, u := range s.st.Users() {
		if u.Verified {
			d.Counts["verified"]++
		}
		if perm.Role(u.Role).Staff() {
			d.Counts["staff"]++
		}
	}
	s.adminPage(w, r, v, "overview", "Обзор", d)
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	s.adminPage(w, r, v, "users", "Пользователи", &adminData{Users: s.st.Users()})
}

// adminUserUpdate changes a role (admins only) or bans / unbans (any staff, not other staff).
func (s *Server) adminUserUpdate(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	u, ok := s.st.UserByID(id)
	if !ok {
		s.notFound(w, r)
		return
	}
	if u.ID == v.ID() {
		s.forbidden(w, r, "Свою роль и статус меняет другой администратор.")
		return
	}
	was := u.Role
	if role := perm.Role(r.PostFormValue("role")); role != "" && string(role) != u.Role {
		if !v.Can(perm.ManageRoles) || !role.Valid() || role == perm.Guest {
			s.forbidden(w, r, "Назначать роли может только администратор.")
			return
		}
		u.Role = string(role)
	}
	switch r.PostFormValue("ban") {
	case "1":
		if perm.Role(u.Role).Staff() && !v.Can(perm.ManageRoles) {
			s.forbidden(w, r, "Сотрудника может заблокировать только администратор.")
			return
		}
		u.Banned = true
	case "0":
		u.Banned = false
	}
	err := s.st.PutUserKeepAdmin(u)
	if errors.Is(err, store.ErrLastAdmin) {
		s.adminPage(w, r, v, "users", "Пользователи", &adminData{Users: s.st.Users(), Status: http.StatusConflict,
			Error: "Это последний администратор: сначала назначьте другого."})
		return
	}
	if err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	if u.Banned || perm.Rank(perm.Role(u.Role)) < perm.Rank(perm.Role(was)) {
		s.st.DeleteSessionsOf(u.ID, "")
	}
	redirect(w, r, "/admin/users?m=saved")
}

func (s *Server) adminModeration(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	s.moderationPage(w, r, v, "")
}

func (s *Server) moderationPage(w http.ResponseWriter, r *http.Request, v *Viewer, errText string) {
	d := &adminData{Revs: s.pendingRevs(), Error: errText, Leads: s.leadViews(s.st.PendingLeads()), Active: s.leadViews(s.st.Leads(0, store.LeadActive)), RefRevs: s.pendingRefRevs(), Reviews: s.pendingReviews(v), PPosts: s.pendingPagePosts(v), Quotes: s.pendingQuotes(v), Uploads: s.uploadRows(s.st.Uploads(store.UpPending))}
	for _, c := range s.st.Pending() {
		u, _ := s.st.UserByID(c.UserID)
		it := modItem{Comment: c, Login: u.Login}
		if t, ok := s.threadTitle(c.Thread); ok {
			it.Href, it.Title = s.threadURL(c.Thread, t), t.Title
		}
		d.Pending = append(d.Pending, it)
	}
	s.adminPage(w, r, v, "moderation", "Премодерация", d)
}

func (s *Server) adminModerate(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status := store.CommentRejected
	if r.PostFormValue("action") == "approve" {
		status = store.CommentPublished
	}
	if err := s.st.SetCommentStatus(id, status, v.ID()); err != nil {
		s.notFound(w, r)
		return
	}
	if c, ok := s.st.CommentByID(id); ok && status == store.CommentPublished {
		if t, ok := s.threadTitle(c.Thread); ok {
			s.notifyReply(c, s.threadURL(c.Thread, t))
		}
	}
	redirect(w, r, "/admin/moderation?m=saved")
}

func (s *Server) adminRevision(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	approve := r.PostFormValue("action") == "approve"
	conflict, err := s.moderateRevision(v, id, approve, r.PostFormValue("note"))
	if err == nil && conflict == "" {
		if rv, ok := s.st.RevisionByID(id); ok {
			t, _ := s.st.TitleByID(rv.TitleID)
			s.notifyDecision(v.ID(), rv.UserID, approve, "Ваша правка «"+t.Title+"»", rv.ModNote, titleURL(t)+"history")
		}
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r)
	case err != nil:
		http.Error(w, "Не удалось сохранить: попробуйте ещё раз", http.StatusConflict)
	case conflict != "":
		s.moderationPage(w, r, v, conflict)
	default:
		redirect(w, r, "/admin/moderation?m=saved")
	}
}

// adminRefRev handles POST /admin/refrevs/{id}: approve or reject a reference edit.
func (s *Server) adminRefRev(w http.ResponseWriter, r *http.Request) {
	v := s.requireStaff(w, r)
	if v == nil {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	approve := r.PostFormValue("action") == "approve"
	conflict, err := s.moderateRef(v, id, approve, r.PostFormValue("note"))
	if err == nil && conflict == "" {
		if rv, ok := s.st.RefRevByID(id); ok {
			s.notifyDecision(v.ID(), rv.UserID, approve, "Ваша правка справочника ("+rv.Summary+")", rv.ModNote, s.refHref(rv))
		}
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r)
	case err != nil:
		http.Error(w, "Не удалось сохранить: попробуйте ещё раз", http.StatusConflict)
	case conflict != "":
		s.moderationPage(w, r, v, conflict)
	default:
		redirect(w, r, "/admin/moderation?m=saved")
	}
}
