// Package perm holds roles, permissions with sub-levels and edit presets.
// The matrix mirrors the mockup (MOCKUP_RND §3) and is enforced server-side.
package perm

type Role string

const (
	Guest     Role = "guest"
	User      Role = "user"     // registered, e-mail not confirmed
	Verified  Role = "verified" // e-mail confirmed
	Trusted   Role = "trusted"
	Moderator Role = "moderator"
	Admin     Role = "admin"
)

type RoleInfo struct {
	ID    Role
	Label string
	Staff bool
	Desc  string
}

var Roles = []RoleInfo{
	{Guest, "Гость", false, "Не вошёл в аккаунт"},
	{User, "Пользователь", false, "Зарегистрирован, почта не подтверждена"},
	{Verified, "Подтвердил почту", false, "Статус «пользователь, который подтвердил почту»"},
	{Trusted, "Доверенный", false, "Выдаётся вручную или за ачивки"},
	{Moderator, "Модератор", true, "Сотрудник"},
	{Admin, "Администратор", true, "Сотрудник, полный доступ"},
}

// Rank is the position of a role in Roles (guest = 0); unknown roles rank -1.
func Rank(r Role) int {
	for i, x := range Roles {
		if x.ID == r {
			return i
		}
	}
	return -1
}

func Info(r Role) RoleInfo {
	for _, x := range Roles {
		if x.ID == r {
			return x
		}
	}
	return Roles[0]
}

func (r Role) Valid() bool { return Info(r).ID == r }
func (r Role) Staff() bool { return Info(r).Staff }

// Perm ids. A permission value is 0 (no) .. N (highest sub-level).
const (
	View          = "view"
	Comment       = "comment"
	Review        = "review"
	Forum         = "forum"
	Collections   = "collections"
	Contribute    = "contribute"
	Maintain      = "maintain"
	CreateSetting = "create_setting"
	Upload        = "upload"
	EditAll       = "edit_all"
	AdminPanel    = "admin_panel"
	ManageRoles   = "manage_roles"
	SiteSettings  = "site_settings" // SITE_RND §7
	Pictures      = "pictures"      // PICTURES_RND §4
)

type PermInfo struct {
	ID     string
	Label  string
	Group  string
	Levels []string // nil = boolean
}

var Perms = []PermInfo{
	{View, "Просмотр контента", "Контент", []string{"0 — общий", "1 — расширенный", "2 — закрытый", "3 — служебный"}},
	{Comment, "Комментарии", "Сообщество", []string{"нет", "с премодерацией", "свободно"}},
	{Review, "Отзывы", "Сообщество", []string{"нет", "отзывы", "отзывы + рецензии"}},
	{Forum, "Форум", "Сообщество", []string{"нет", "чтение", "ответы", "создание тем"}},
	{Collections, "Подборки", "Сообщество", []string{"нет", "личные", "публичные"}},
	{Contribute, "Вклад в сеттинг (правки)", "Сеттинги", []string{"нет", "по пресету", "без премодерации"}},
	{Maintain, "Вести сеттинг", "Сеттинги", nil},
	{CreateSetting, "Создавать сеттинги", "Сеттинги", nil},
	{Upload, "Выкладывать видео", "Сеттинги", []string{"нет", "с премодерацией", "свободно"}},
	{Pictures, "Картинки: постеры, кадры, фото", "Сеттинги", nil},
	{EditAll, "Редактировать всё", "Администрирование", nil},
	{AdminPanel, "Админ-панель", "Администрирование", nil},
	{ManageRoles, "Назначать роли", "Администрирование", nil},
	{SiteSettings, "Облик сайта", "Администрирование", nil},
}

// Matrix: role -> perm -> value.
var Matrix = map[Role]map[string]int{
	Guest:     {View: 0, Comment: 0, Review: 0, Forum: 1, Collections: 0, Contribute: 0, Upload: 0},
	User:      {View: 0, Comment: 1, Review: 1, Forum: 2, Collections: 1, Contribute: 0, Upload: 0},
	Verified:  {View: 1, Comment: 2, Review: 2, Forum: 3, Collections: 2, Contribute: 1, Upload: 1},
	Trusted:   {View: 2, Comment: 2, Review: 2, Forum: 3, Collections: 2, Contribute: 1, Maintain: 1, CreateSetting: 1, Upload: 1},
	Moderator: {View: 3, Comment: 2, Review: 2, Forum: 3, Collections: 2, Contribute: 2, Maintain: 1, CreateSetting: 1, Upload: 2, Pictures: 1, EditAll: 1, AdminPanel: 1},
	Admin:     {View: 3, Comment: 2, Review: 2, Forum: 3, Collections: 2, Contribute: 2, Maintain: 1, CreateSetting: 1, Upload: 2, Pictures: 1, EditAll: 1, AdminPanel: 1, ManageRoles: 1, SiteSettings: 1},
}

// Value returns the permission level of a role (0 for unknown).
func Value(r Role, id string) int { return Matrix[r][id] }

// Can reports whether the role has at least level min (min 1 for booleans).
func Can(r Role, id string, min int) bool { return Value(r, id) >= min }

// Level is the content access level of a role.
func Level(r Role) int { return Value(r, View) }

// ---------- edit presets ----------

type Who string

const (
	WhoAny    Who = "any"
	WhoLevels Who = "levels"
	WhoStaff  Who = "staff"
)

// Preset: "редактируют [любой уровень / конкретные уровни / только сотрудники] + премодерация".
type Preset struct {
	ID     string
	Label  string
	Who    Who
	Levels []int
	Premod bool
}

var Presets = []Preset{
	{"open", "Открытый", WhoAny, nil, true},
	{"community", "Сообщество", WhoLevels, []int{1, 2}, false},
	{"staff", "Только сотрудники", WhoStaff, nil, false},
}

func PresetByID(id string) Preset {
	for _, p := range Presets {
		if p.ID == id {
			return p
		}
	}
	return Presets[0]
}

type EditRight struct {
	OK     bool
	Premod bool // edits go to the moderation queue
}

// CanEdit decides whether a role may edit a setting governed by preset p.
func CanEdit(r Role, p Preset) EditRight {
	if Can(r, EditAll, 1) {
		return EditRight{OK: true}
	}
	c := Value(r, Contribute)
	if c == 0 || p.Who == WhoStaff {
		return EditRight{}
	}
	if p.Who == WhoLevels {
		lv, ok := Level(r), false
		for _, x := range p.Levels {
			ok = ok || x == lv
		}
		if !ok {
			return EditRight{}
		}
	}
	return EditRight{OK: true, Premod: p.Premod && c < 2}
}
