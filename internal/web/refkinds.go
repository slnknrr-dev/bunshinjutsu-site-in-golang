// The five reference kinds for the edit engine (refedit.go) and their routes:
// person, studio (global, "open" preset) and character, dub, credits (follow
// their setting). Fields and rights: REFEDIT_RND §2–§3.
package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/store"
)

const (
	maxName = 100
	maxText = 3000
)

type refKinds struct {
	person    *refKind[store.Person]
	studio    *refKind[store.Studio]
	character *refKind[store.Character]
	dub       *refKind[store.Dub]
	credits   *refKind[store.Credits]
}

// ---------- shared parsing ----------

func formText(r *http.Request, name string, max int) string {
	return trim(strings.TrimSpace(r.PostFormValue(name)), max)
}

func formYear(r *http.Request, name, label string, min int, errs *[]string) int {
	s := strings.TrimSpace(r.PostFormValue(name))
	if s == "" {
		return 0
	}
	y, err := strconv.Atoi(s)
	if err != nil || y < min || y > time.Now().Year() {
		*errs = append(*errs, label+": год от "+strconv.Itoa(min)+" до текущего.")
		return 0
	}
	return y
}

// personSlug resolves a typed name (name, original name or slug) to a person.
func (s *Server) personSlug(name string) (string, bool) {
	n := fold(strings.TrimSpace(name))
	if n == "" {
		return "", true
	}
	for _, p := range s.st.People() {
		if fold(p.Name) == n || fold(p.Orig) == n || p.Slug == n {
			return p.Slug, true
		}
	}
	return "", false
}

func (s *Server) personName(slug string) string {
	if p, ok := s.st.Person(slug); ok {
		return p.Name
	}
	return slug
}

func (s *Server) studioName(slug string) string {
	if x, ok := s.st.Studio(slug); ok {
		return x.Name
	}
	return slug
}

// uniqueSlug picks base, base-2, base-3 … not taken by kind (and not "new").
func (s *Server) uniqueSlug(kind, base string) string {
	if base == "" {
		base = kind
	}
	slug := base
	for i := 2; slug == "new" || s.st.RefExists(kind, slug); i++ {
		slug = base + "-" + strconv.Itoa(i)
	}
	return slug
}

func (s *Server) titleOf(id int64) store.Title {
	t, _ := s.st.TitleByID(id)
	return t
}

// ---------- kinds ----------

func (s *Server) newRefKinds() refKinds {
	var k refKinds
	s.refKinds = map[string]refHandler{}

	k.person = &refKind[store.Person]{
		entity: store.RefPerson, noun: "личность",
		fields: fieldset[store.Person]{
			{Key: "name", Label: "Имя", get: func(p *store.Person) string { return p.Name }, copy: func(d, x *store.Person) { d.Name = x.Name }},
			{Key: "orig", Label: "Оригинальное имя", get: func(p *store.Person) string { return p.Orig }, copy: func(d, x *store.Person) { d.Orig = x.Orig }},
			{Key: "born", Label: "Год рождения", get: func(p *store.Person) string { return yearText(p.Born) }, copy: func(d, x *store.Person) { d.Born = x.Born }},
			{Key: "country", Label: "Страна", get: func(p *store.Person) string { return p.Country }, copy: func(d, x *store.Person) { d.Country = x.Country }},
			{Key: "roles", Label: "Роли", get: func(p *store.Person) string {
				var ls []string
				for _, r := range p.Roles {
					ls = append(ls, personRole[r])
				}
				return strings.Join(ls, ", ")
			}, copy: func(d, x *store.Person) { d.Roles = slices.Clone(x.Roles) }},
			{Key: "bio", Label: "Биография", Long: true, get: func(p *store.Person) string { return p.Bio }, copy: func(d, x *store.Person) { d.Bio = x.Bio }},
		},
		load:       s.st.Person,
		keyOf:      func(p *store.Person) string { return p.Slug },
		version:    func(p *store.Person) int { return p.Version },
		setVersion: func(p *store.Person, n int) { p.Version = n },
		page:       func(p *store.Person) string { return "/p/" + p.Slug },
		base:       func(p *store.Person) string { return "/p/" + p.Slug + "/" },
		name:       func(p *store.Person) string { return p.Name },
		parse: func(r *http.Request, p store.Person, isNew bool) (store.Person, []string) {
			var errs []string
			r.ParseForm()
			if p.Name = formText(r, "name", maxName); p.Name == "" {
				errs = append(errs, "Укажите имя.")
			}
			p.Orig, p.Country, p.Bio = formText(r, "orig", maxName), formText(r, "country", 60), formText(r, "bio", maxText)
			p.Born = formYear(r, "born", "Год рождения", 1850, &errs)
			p.Roles = nil
			for _, rl := range store.PersonRoles {
				if slices.Contains(r.PostForm["roles"], rl) {
					p.Roles = append(p.Roles, rl)
				}
			}
			if len(p.Roles) == 0 {
				errs = append(errs, "Отметьте хотя бы одну роль.")
			}
			return p, errs
		},
		form: func(p *store.Person, f *refForm) {
			f.V = map[string]string{"name": p.Name, "orig": p.Orig, "born": yearInput(p.Born), "country": p.Country, "bio": p.Bio}
			for _, rl := range store.PersonRoles {
				f.Roles = append(f.Roles, choice{rl, personRole[rl], slices.Contains(p.Roles, rl)})
			}
		},
		assignKey: func(p *store.Person) {
			p.Slug = s.uniqueSlug(store.RefPerson, slugify(translit(cmpOr(p.Orig, p.Name))))
			p.Hue = strHash(p.Slug) % 360
		},
	}

	k.studio = &refKind[store.Studio]{
		entity: store.RefStudio, noun: "студия",
		fields: fieldset[store.Studio]{
			{Key: "name", Label: "Название", get: func(x *store.Studio) string { return x.Name }, copy: func(d, x *store.Studio) { d.Name = x.Name }},
			{Key: "kind", Label: "Вид", get: func(x *store.Studio) string { return studioKind[x.Kind] }, copy: func(d, x *store.Studio) { d.Kind = x.Kind }},
			{Key: "founded", Label: "Год основания", get: func(x *store.Studio) string { return yearText(x.Founded) }, copy: func(d, x *store.Studio) { d.Founded = x.Founded }},
			{Key: "country", Label: "Страна", get: func(x *store.Studio) string { return x.Country }, copy: func(d, x *store.Studio) { d.Country = x.Country }},
			{Key: "desc", Label: "Описание", Long: true, get: func(x *store.Studio) string { return x.Desc }, copy: func(d, x *store.Studio) { d.Desc = x.Desc }},
		},
		load:       s.st.Studio,
		keyOf:      func(x *store.Studio) string { return x.Slug },
		version:    func(x *store.Studio) int { return x.Version },
		setVersion: func(x *store.Studio, n int) { x.Version = n },
		page:       func(x *store.Studio) string { return "/studio/" + x.Slug },
		base:       func(x *store.Studio) string { return "/studio/" + x.Slug + "/" },
		name:       func(x *store.Studio) string { return x.Name },
		parse: func(r *http.Request, x store.Studio, isNew bool) (store.Studio, []string) {
			var errs []string
			if x.Name = formText(r, "name", maxName); x.Name == "" {
				errs = append(errs, "Укажите название.")
			}
			if x.Kind = r.PostFormValue("kind"); studioKind[x.Kind] == "" {
				errs = append(errs, "Выберите вид студии.")
			}
			x.Founded = formYear(r, "founded", "Год основания", 1880, &errs)
			x.Country, x.Desc = formText(r, "country", 60), formText(r, "desc", maxText)
			return x, errs
		},
		form: func(x *store.Studio, f *refForm) {
			f.V = map[string]string{"name": x.Name, "founded": yearInput(x.Founded), "country": x.Country, "desc": x.Desc}
			for _, kd := range []string{store.StudioAnim, store.StudioLive, store.StudioDub} {
				f.Choices["kind"] = append(f.Choices["kind"], choice{kd, studioKind[kd], x.Kind == kd})
			}
		},
		assignKey: func(x *store.Studio) {
			x.Slug = s.uniqueSlug(store.RefStudio, slugify(translit(x.Name)))
			x.Hue = strHash(x.Slug) % 360
		},
	}

	k.character = &refKind[store.Character]{
		entity: store.RefCharacter, noun: "персонаж",
		fields: fieldset[store.Character]{
			{Key: "name", Label: "Имя", get: func(c *store.Character) string { return c.Name }, copy: func(d, x *store.Character) { d.Name = x.Name }},
			{Key: "desc", Label: "Описание", Long: true, get: func(c *store.Character) string { return c.Desc }, copy: func(d, x *store.Character) { d.Desc = x.Desc }},
			{Key: "original", Label: "Исполнитель оригинала", get: func(c *store.Character) string { return s.personName(c.Original) }, copy: func(d, x *store.Character) { d.Original = x.Original }},
		},
		load:       s.st.Character,
		keyOf:      func(c *store.Character) string { return c.Slug },
		version:    func(c *store.Character) int { return c.Version },
		setVersion: func(c *store.Character, n int) { c.Version = n },
		owner:      func(c *store.Character) int64 { return c.TitleID },
		page:       func(c *store.Character) string { return "/c/" + c.Slug },
		base:       func(c *store.Character) string { return "/c/" + c.Slug + "/" },
		name:       func(c *store.Character) string { return c.Name },
		parse: func(r *http.Request, c store.Character, isNew bool) (store.Character, []string) {
			var errs []string
			if c.Name = formText(r, "name", maxName); c.Name == "" {
				errs = append(errs, "Укажите имя.")
			}
			c.Desc = formText(r, "desc", maxText)
			orig := formText(r, "original", maxName)
			if slug, ok := s.personSlug(orig); ok {
				c.Original = slug
			} else {
				errs = append(errs, "Нет такой личности: «"+orig+"». Сначала добавьте её.")
			}
			return c, errs
		},
		form: func(c *store.Character, f *refForm) {
			f.V = map[string]string{"name": c.Name, "desc": c.Desc, "original": s.personNameOrEmpty(c.Original)}
			if c.TitleID != 0 {
				f.Back = titleURL(s.titleOf(c.TitleID)) + "#credits"
				f.Heading += " · " + s.titleOf(c.TitleID).Title
			}
		},
		assignKey: func(c *store.Character) {
			c.Slug = s.uniqueSlug(store.RefCharacter, slugify(translit(c.Name))+"-"+strconv.FormatInt(c.TitleID, 10))
			c.Hue = strHash(c.Slug) % 360
		},
	}

	k.dub = &refKind[store.Dub]{
		entity: store.RefDub, noun: "озвучка",
		fields: fieldset[store.Dub]{
			{Key: "studio", Label: "Студия", get: func(d *store.Dub) string { return s.studioName(d.Studio) }, copy: func(d, x *store.Dub) { d.Studio = x.Studio }},
			{Key: "kind", Label: "Вид", get: func(d *store.Dub) string { return dubKind[d.Kind] }, copy: func(d, x *store.Dub) { d.Kind = x.Kind }},
			{Key: "cast", Label: "Состав", Long: true, get: func(d *store.Dub) string { return s.castText(d) }, copy: func(d, x *store.Dub) { d.Cast = slices.Clone(x.Cast) }},
		},
		load: func(key string) (store.Dub, bool) {
			id, _ := strconv.ParseInt(key, 10, 64)
			for _, d := range s.st.Dubs(0) {
				if d.ID == id {
					return d, true
				}
			}
			return store.Dub{}, false
		},
		keyOf:      func(d *store.Dub) string { return strconv.FormatInt(d.ID, 10) },
		version:    func(d *store.Dub) int { return d.Version },
		setVersion: func(d *store.Dub, n int) { d.Version = n },
		owner:      func(d *store.Dub) int64 { return d.TitleID },
		page:       func(d *store.Dub) string { return titleURL(s.titleOf(d.TitleID)) + "#credits" },
		base:       func(d *store.Dub) string { return "/dub/" + strconv.FormatInt(d.ID, 10) + "/" },
		name: func(d *store.Dub) string {
			return "озвучка " + s.studioName(d.Studio) + " · " + s.titleOf(d.TitleID).Title
		},
		parse: func(r *http.Request, d store.Dub, isNew bool) (store.Dub, []string) {
			var errs []string
			if st, ok := s.st.Studio(r.PostFormValue("studio")); ok && st.Kind == store.StudioDub {
				d.Studio = st.Slug
			} else {
				errs = append(errs, "Выберите студию озвучки.")
			}
			if d.Kind = r.PostFormValue("kind"); dubKind[d.Kind] == "" {
				errs = append(errs, "Выберите вид озвучки.")
			}
			d.Cast = nil
			for _, c := range s.st.CharactersOf(d.TitleID) {
				name := formText(r, "v_"+c.Slug, maxName)
				slug, ok := s.personSlug(name)
				switch {
				case !ok:
					errs = append(errs, "Нет такой личности: «"+name+"» ("+c.Name+").")
				case slug != "":
					d.Cast = append(d.Cast, store.DubVoice{Person: slug, Character: c.Slug})
				}
			}
			if len(d.Cast) == 0 && len(errs) == 0 {
				errs = append(errs, "Укажите хотя бы один голос.")
			}
			return d, errs
		},
		form: func(d *store.Dub, f *refForm) {
			f.V = map[string]string{}
			for _, st := range s.st.Studios() {
				if st.Kind == store.StudioDub {
					f.Choices["studio"] = append(f.Choices["studio"], choice{st.Slug, st.Name, d.Studio == st.Slug})
				}
			}
			for _, kd := range []string{"dub", "voiceover"} {
				f.Choices["kind"] = append(f.Choices["kind"], choice{kd, dubKind[kd], d.Kind == kd})
			}
			voice := map[string]string{}
			for _, v := range d.Cast {
				voice[v.Character] = v.Person
			}
			for _, c := range s.st.CharactersOf(d.TitleID) {
				f.Rows = append(f.Rows, formRow{"v_" + c.Slug, c.Name, s.personNameOrEmpty(voice[c.Slug])})
			}
			f.Back = titleURL(s.titleOf(d.TitleID)) + "#credits"
			if f.New {
				f.Heading += " · " + s.titleOf(d.TitleID).Title
			}
		},
	}

	k.credits = &refKind[store.Credits]{
		entity: store.RefCredits, noun: "создатели",
		fields: fieldset[store.Credits]{
			{Key: "author", Label: personRole[store.RoleAuthor], get: func(c *store.Credits) string { return s.personNameOrEmpty(c.Author) }, copy: func(d, x *store.Credits) { d.Author = x.Author }},
			{Key: "director", Label: personRole[store.RoleDirector], get: func(c *store.Credits) string { return s.personNameOrEmpty(c.Director) }, copy: func(d, x *store.Credits) { d.Director = x.Director }},
			{Key: "writer", Label: personRole[store.RoleWriter], get: func(c *store.Credits) string { return s.personNameOrEmpty(c.Writer) }, copy: func(d, x *store.Credits) { d.Writer = x.Writer }},
			{Key: "composer", Label: personRole[store.RoleComposer], get: func(c *store.Credits) string { return s.personNameOrEmpty(c.Composer) }, copy: func(d, x *store.Credits) { d.Composer = x.Composer }},
			{Key: "producer", Label: personRole[store.RoleProducer], get: func(c *store.Credits) string { return s.personNameOrEmpty(c.Producer) }, copy: func(d, x *store.Credits) { d.Producer = x.Producer }},
			{Key: "studio", Label: "Студия", get: func(c *store.Credits) string {
				if c.Studio == "" {
					return ""
				}
				return s.studioName(c.Studio)
			}, copy: func(d, x *store.Credits) { d.Studio = x.Studio }},
		},
		load: func(key string) (store.Credits, bool) {
			id, _ := strconv.ParseInt(key, 10, 64)
			if _, ok := s.st.TitleByID(id); !ok {
				return store.Credits{}, false
			}
			c := s.st.CreditsOf(id)
			c.TitleID = id
			return c, true
		},
		keyOf:      func(c *store.Credits) string { return strconv.FormatInt(c.TitleID, 10) },
		version:    func(c *store.Credits) int { return c.Version },
		setVersion: func(c *store.Credits, n int) { c.Version = n },
		owner:      func(c *store.Credits) int64 { return c.TitleID },
		page:       func(c *store.Credits) string { return titleURL(s.titleOf(c.TitleID)) + "#credits" },
		base:       func(c *store.Credits) string { return titleURL(s.titleOf(c.TitleID)) + "credits/" },
		name:       func(c *store.Credits) string { return "создатели · " + s.titleOf(c.TitleID).Title },
		parse: func(r *http.Request, c store.Credits, isNew bool) (store.Credits, []string) {
			var errs []string
			set := map[string]*string{store.RoleAuthor: &c.Author, store.RoleDirector: &c.Director, store.RoleWriter: &c.Writer,
				store.RoleComposer: &c.Composer, store.RoleProducer: &c.Producer}
			for _, rl := range store.MakerRoles {
				name := formText(r, "m_"+rl, maxName)
				if slug, ok := s.personSlug(name); ok {
					*set[rl] = slug
				} else {
					errs = append(errs, "Нет такой личности: «"+name+"» ("+personRole[rl]+").")
				}
			}
			c.Studio = ""
			if st, ok := s.st.Studio(r.PostFormValue("studio")); ok && st.Kind != store.StudioDub {
				c.Studio = st.Slug
			}
			return c, errs
		},
		form: func(c *store.Credits, f *refForm) {
			for _, rl := range store.MakerRoles {
				f.Rows = append(f.Rows, formRow{"m_" + rl, personRole[rl], s.personNameOrEmpty(c.ByRole(rl))})
			}
			f.Choices["studio"] = []choice{{"", "—", c.Studio == ""}}
			for _, st := range s.st.Studios() {
				if st.Kind != store.StudioDub {
					f.Choices["studio"] = append(f.Choices["studio"], choice{st.Slug, st.Name, c.Studio == st.Slug})
				}
			}
			f.Heading = "Правка: создатели · " + s.titleOf(c.TitleID).Title
			f.Back = titleURL(s.titleOf(c.TitleID)) + "#credits"
		},
	}

	s.refKinds[store.RefPerson] = k.person
	s.refKinds[store.RefStudio] = k.studio
	s.refKinds[store.RefCharacter] = k.character
	s.refKinds[store.RefDub] = k.dub
	s.refKinds[store.RefCredits] = k.credits
	return k
}

func (s *Server) personNameOrEmpty(slug string) string {
	if slug == "" {
		return ""
	}
	return s.personName(slug)
}

// castText renders a dub cast for diffs, in the order of the setting's characters.
func (s *Server) castText(d *store.Dub) string {
	var lines []string
	for _, c := range s.st.CharactersOf(d.TitleID) {
		for _, v := range d.Cast {
			if v.Character == c.Slug {
				lines = append(lines, s.personName(v.Person)+" — "+c.Name)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func yearInput(y int) string {
	if y == 0 {
		return ""
	}
	return strconv.Itoa(y)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---------- routes ----------

func (s *Server) refRoutes(h func(string, func(http.ResponseWriter, *http.Request))) {
	k := s.rk
	key := func(r *http.Request) string { return r.PathValue("key") }
	rev := func(r *http.Request) int64 { id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return id }

	h("GET /p/new", func(w http.ResponseWriter, r *http.Request) { refNewForm(s, k.person, w, r, store.Person{}) })
	h("POST /p/new", func(w http.ResponseWriter, r *http.Request) { refCreateSave(s, k.person, w, r, store.Person{}) })
	h("GET /p/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditForm(s, k.person, w, r, key(r)) })
	h("POST /p/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditSave(s, k.person, w, r, key(r)) })
	h("GET /p/{key}/history", func(w http.ResponseWriter, r *http.Request) { refHistory(s, k.person, w, r, key(r), "") })
	h("POST /p/{key}/history/{id}/undo", func(w http.ResponseWriter, r *http.Request) { refUndo(s, k.person, w, r, key(r), rev(r)) })

	h("GET /studio/new", func(w http.ResponseWriter, r *http.Request) { refNewForm(s, k.studio, w, r, store.Studio{}) })
	h("POST /studio/new", func(w http.ResponseWriter, r *http.Request) { refCreateSave(s, k.studio, w, r, store.Studio{}) })
	h("GET /studio/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditForm(s, k.studio, w, r, key(r)) })
	h("POST /studio/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditSave(s, k.studio, w, r, key(r)) })
	h("GET /studio/{key}/history", func(w http.ResponseWriter, r *http.Request) { refHistory(s, k.studio, w, r, key(r), "") })
	h("POST /studio/{key}/history/{id}/undo", func(w http.ResponseWriter, r *http.Request) { refUndo(s, k.studio, w, r, key(r), rev(r)) })

	h("GET /c/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditForm(s, k.character, w, r, key(r)) })
	h("POST /c/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditSave(s, k.character, w, r, key(r)) })
	h("GET /c/{key}/history", func(w http.ResponseWriter, r *http.Request) { refHistory(s, k.character, w, r, key(r), "") })
	h("POST /c/{key}/history/{id}/undo", func(w http.ResponseWriter, r *http.Request) { refUndo(s, k.character, w, r, key(r), rev(r)) })

	h("GET /dub/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditForm(s, k.dub, w, r, key(r)) })
	h("POST /dub/{key}/edit", func(w http.ResponseWriter, r *http.Request) { refEditSave(s, k.dub, w, r, key(r)) })
	h("GET /dub/{key}/history", func(w http.ResponseWriter, r *http.Request) { refHistory(s, k.dub, w, r, key(r), "") })
	h("POST /dub/{key}/history/{id}/undo", func(w http.ResponseWriter, r *http.Request) { refUndo(s, k.dub, w, r, key(r), rev(r)) })
}

// titleRefRoute handles …/credits/edit, …/credits/history[/{id}/undo],
// …/characters/new and …/dubs/new under a setting; false if parts is not one of them.
func (s *Server) titleRefRoute(w http.ResponseWriter, r *http.Request, t *store.Title, parts []string) bool {
	k, key := s.rk, strconv.FormatInt(t.ID, 10)
	post := r.Method == http.MethodPost
	switch p := strings.Join(parts[1:], "/"); {
	case p == "credits/edit" && post:
		refEditSave(s, k.credits, w, r, key)
	case p == "credits/edit":
		refEditForm(s, k.credits, w, r, key)
	case p == "credits/history" && !post:
		refHistory(s, k.credits, w, r, key, "")
	case len(parts) == 5 && parts[1] == "credits" && parts[2] == "history" && parts[4] == "undo" && post:
		id, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil {
			return false
		}
		refUndo(s, k.credits, w, r, key, id)
	case p == "characters/new" && post:
		refCreateSave(s, k.character, w, r, store.Character{TitleID: t.ID})
	case p == "characters/new":
		refNewForm(s, k.character, w, r, store.Character{TitleID: t.ID})
	case p == "dubs/new" && post:
		refCreateSave(s, k.dub, w, r, store.Dub{TitleID: t.ID, Kind: "voiceover"})
	case p == "dubs/new":
		refNewForm(s, k.dub, w, r, store.Dub{TitleID: t.ID, Kind: "voiceover"})
	default:
		return false
	}
	return true
}
