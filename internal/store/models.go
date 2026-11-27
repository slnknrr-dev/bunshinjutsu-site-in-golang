package store

import "time"

// Kind is a title type; it is also the first URL segment (/dorama/…).
type Kind string

const (
	KindSerial  Kind = "serial"
	KindMovie   Kind = "movie"
	KindAnime   Kind = "anime"
	KindDorama  Kind = "dorama"
	KindCartoon Kind = "cartoon"
)

var Kinds = []Kind{KindMovie, KindSerial, KindDorama, KindAnime, KindCartoon}

func (k Kind) Valid() bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

type Ratings struct {
	Site float64 `json:"site"`
	KP   float64 `json:"kp"`
	IMDB float64 `json:"imdb"`
}

type Votes struct {
	Up   int `json:"up"`
	Down int `json:"down"`
}

type Season struct {
	N        int `json:"n"`
	Episodes int `json:"episodes"`
	Year     int `json:"year"`
	Aired    int `json:"aired"`
}

// Title is a "setting": a film or a series with seasons.
type Title struct {
	ID          int64    `json:"id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Orig        string   `json:"orig"`
	Kind        Kind     `json:"kind"`
	Year        int      `json:"year"`
	YearEnd     int      `json:"year_end,omitempty"`
	Countries   []string `json:"countries"`
	Genres      []string `json:"genres"`
	Source      string   `json:"source"`
	Status      string   `json:"status"` // ongoing | finished | announced
	Ratings     Ratings  `json:"ratings"`
	Votes       Votes    `json:"votes"`
	Access      int      `json:"access"` // required view level
	Age         string   `json:"age"`
	Duration    int      `json:"duration"` // minutes per episode / film
	Director    string   `json:"director"`
	Cast        []string `json:"cast"`
	Description string   `json:"description"`
	Seasons     []Season `json:"seasons"`
	Hue         int      `json:"hue"`
	Quality     string   `json:"quality"`
	EditPreset  string   `json:"edit_preset"`
	Added       string   `json:"added"` // YYYY-MM-DD

	// Version grows with every applied edit (optimistic locking for the edit form).
	Version int `json:"version,omitempty"`
	// Draft settings are visible only to staff and their creator until approved.
	Draft     bool  `json:"draft,omitempty"`
	CreatedBy int64 `json:"created_by,omitempty"`
}

const (
	RevCreate = "create"
	RevEdit   = "edit"
	RevUndo   = "undo"

	RevPending  = "pending"
	RevApplied  = "applied"
	RevRejected = "rejected"
)

// Revision is one change of a setting, with full snapshots on both sides,
// so it can be shown as a diff, approved later (three-way merge) or undone.
type Revision struct {
	ID          int64     `json:"id"`
	TitleID     int64     `json:"title_id"`
	UserID      int64     `json:"user_id"`
	Kind        string    `json:"kind"`
	Status      string    `json:"status"`
	Summary     string    `json:"summary,omitempty"`
	Fields      []string  `json:"fields"`
	Before      Title     `json:"before"`
	After       Title     `json:"after"`
	BaseVersion int       `json:"base_version"`
	UndoOf      int64     `json:"undo_of,omitempty"`
	Created     time.Time `json:"created"`
	ModBy       int64     `json:"mod_by,omitempty"`
	ModAt       time.Time `json:"mod_at,omitzero"`
	ModNote     string    `json:"mod_note,omitempty"`
}

func (t *Title) Season(n int) *Season {
	for i := range t.Seasons {
		if t.Seasons[i].N == n {
			return &t.Seasons[i]
		}
	}
	return nil
}

func (t *Title) AiredEpisodes() (aired, total int) {
	for _, s := range t.Seasons {
		aired += s.Aired
		total += s.Episodes
	}
	return
}

type User struct {
	ID       int64     `json:"id"`
	Login    string    `json:"login"`
	Email    string    `json:"email"`
	PassHash string    `json:"pass_hash"`
	Role     string    `json:"role"`
	Verified bool      `json:"verified"`
	Banned   bool      `json:"banned"`
	Created  time.Time `json:"created"`
	// NotifMail: which notification kinds also go by e-mail; nil = the defaults (FEED_RND §4)
	NotifMail map[string]bool `json:"notif_mail,omitempty"`
}

// Session is stored by the SHA-256 of the cookie value, never the value itself.
type Session struct {
	Hash    string    `json:"hash"`
	UserID  int64     `json:"user_id"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	Agent   string    `json:"agent"`
	IP      string    `json:"ip"`
}

// Token is a one-time e-mail token (confirm / reset), stored hashed.
type Token struct {
	Hash    string    `json:"hash"`
	Kind    string    `json:"kind"`
	UserID  int64     `json:"user_id"`
	Expires time.Time `json:"expires"`
}

const (
	CommentPublished = "published"
	CommentPending   = "pending"
	CommentRejected  = "rejected"
)

// Comment belongs to a thread key: "t1" (title), "t1s2" (season), "t1s2e3" (episode).
type Comment struct {
	ID      int64     `json:"id"`
	Thread  string    `json:"thread"`
	UserID  int64     `json:"user_id"`
	Parent  int64     `json:"parent,omitempty"`
	Text    string    `json:"text"`
	Status  string    `json:"status"`
	Created time.Time `json:"created"`
	// ModBy is the moderator who approved/rejected it.
	ModBy int64 `json:"mod_by,omitempty"`
}
