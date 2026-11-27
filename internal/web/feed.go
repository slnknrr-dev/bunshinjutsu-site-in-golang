// The feed: /feed is built on request from what the viewer follows — reviews,
// collections, forum topics, accepted edits and new episodes (FEED_RND §3).
package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/store"
)

const feedPage = 50

type feedItem struct {
	At      time.Time
	Kind    string // review, collection, topic, edit, episode, refedit
	Icon    string
	Who     string
	WhoHref string
	Text    string
	Href    string
	key     string // dedupe: the same review can come through a member and a title
}

type followRow struct {
	Target, Label, Href, Kind string
}

type feedData struct {
	Items   []feedItem
	Follows []followRow
	Next    string // "before" for the next page: Unix nanoseconds of the last item
}

// feedItems collects everything new from the viewer's follows, newest first.
func (s *Server) feedItems(v *Viewer, follows []store.Follow) ([]feedItem, []followRow) {
	var items []feedItem
	var rows []followRow
	logins := map[int64]string{}
	login := func(id int64) string {
		if l, ok := logins[id]; ok {
			return l
		}
		u, _ := s.st.UserByID(id)
		logins[id] = u.Login
		return u.Login
	}
	title := func(id int64) (store.Title, bool) {
		t, ok := s.st.TitleByID(id)
		return t, ok && v.Sees(&t)
	}
	reviewItem := func(x store.Review) (feedItem, bool) {
		t, ok := title(x.TitleID)
		if !ok {
			return feedItem{}, false
		}
		kind, verb := "отзыв", "оставил(а) отзыв"
		if x.Kind == store.CritiqueKind {
			kind, verb = "рецензия", "написал(а) рецензию"
		}
		at := x.Created
		if !x.Edited.IsZero() {
			at = x.Edited
		}
		u := login(x.UserID)
		return feedItem{At: at, Kind: "review", Icon: "★", Who: u, WhoHref: "/u/" + u,
			Text: verb + " на «" + t.Title + "» · " + strconv.Itoa(x.Score) + "/10: " + clip(x.Text, 200),
			Href: titleURL(t) + "#rv" + strconv.FormatInt(x.ID, 10), key: "r" + strconv.FormatInt(x.ID, 10) + kind}, true
	}
	collItem := func(c store.Collection) feedItem {
		u := login(c.OwnerID)
		verb := "обновил(а) подборку"
		if c.Updated.Equal(c.Created) {
			verb = "создал(а) подборку"
		}
		return feedItem{At: c.Updated, Kind: "collection", Icon: "☰", Who: u, WhoHref: "/u/" + u,
			Text: verb + " «" + c.Title + "» · " + strconv.Itoa(len(c.Items)) + " " + Plural(len(c.Items), "сеттинг", "сеттинга", "сеттингов"),
			Href: "/collections/" + strconv.FormatInt(c.ID, 10), key: "c" + strconv.FormatInt(c.ID, 10)}
	}
	for _, f := range follows {
		kind, key, _ := strings.Cut(f.Target, ":")
		id, _ := strconv.ParseInt(key, 10, 64)
		switch kind {
		case "u":
			u, ok := s.st.UserByID(id)
			if !ok {
				continue
			}
			rows = append(rows, followRow{f.Target, u.Login, "/u/" + u.Login, "участник"})
			for _, x := range s.st.ReviewsBy(id, false) {
				if it, ok := reviewItem(x); ok {
					items = append(items, it)
				}
			}
			for _, c := range s.st.Collections(id) {
				if c.Public {
					items = append(items, collItem(c))
				}
			}
			for _, t := range s.st.TopicsBy(id) {
				if sec, ok := s.st.SectionByID(t.SectionID); ok && sec.MinLevel <= v.Level() {
					items = append(items, feedItem{At: t.Created, Kind: "topic", Icon: "💬", Who: u.Login, WhoHref: "/u/" + u.Login,
						Text: "начал(а) тему «" + t.Title + "» в разделе «" + sec.Title + "»", Href: "/forum/t/" + strconv.FormatInt(t.ID, 10), key: "f" + strconv.FormatInt(t.ID, 10)})
				}
			}
		case "p", "s":
			entity, href, name := store.RefPerson, "/p/"+key, key
			if kind == "s" {
				entity, href = store.RefStudio, "/studio/"+key
				if x, ok := s.st.Studio(key); ok {
					name = x.Name
				} else {
					continue
				}
			} else if x, ok := s.st.Person(key); ok {
				name = x.Name
			} else {
				continue
			}
			rows = append(rows, followRow{f.Target, name, href, map[string]string{"p": "личность", "s": "студия"}[kind]})
			for _, x := range s.st.PagePosts(f.Target, 0, false) {
				items = append(items, feedItem{At: x.Created, Kind: "post", Icon: "✦", Who: name, WhoHref: href,
					Text: postKindLabel(x.Kind) + ": " + clip(x.Text, 200), Href: href + "#pp" + strconv.FormatInt(x.ID, 10), key: "pp" + strconv.FormatInt(x.ID, 10)})
			}
			if kind == "p" {
				for _, q := range s.st.Quotes(key, 0, false) {
					if at := s.momentView(v, &q.At); at != nil {
						items = append(items, feedItem{At: q.Created, Kind: "quote", Icon: "❝", Who: name, WhoHref: href,
							Text: "цитата: «" + clip(q.Text, 160) + "» — " + at.Label, Href: href + "#q" + strconv.FormatInt(q.ID, 10), key: "q" + strconv.FormatInt(q.ID, 10)})
					}
				}
			}
			for _, x := range s.st.RefRevsOf(entity, key) {
				if x.Status != store.RevApplied {
					continue
				}
				items = append(items, feedItem{At: cmp.Or(x.ModAt, x.Created), Kind: "refedit", Icon: "✎", Who: name, WhoHref: href,
					Text: "страница обновлена: " + cmp.Or(x.Summary, strings.Join(x.Fields, ", ")), Href: href, key: "x" + strconv.FormatInt(x.ID, 10)})
			}
		case "c":
			c, ok := s.st.CollectionByID(id)
			if !ok || !c.Public {
				continue
			}
			rows = append(rows, followRow{f.Target, c.Title, "/collections/" + key, "подборка"})
			items = append(items, collItem(c))
		case "t":
			t, ok := title(id)
			if !ok {
				continue
			}
			rows = append(rows, followRow{f.Target, t.Title, titleURL(t), "сеттинг"})
			for _, x := range s.st.Reviews(id, 0, false) {
				if it, ok := reviewItem(x); ok {
					items = append(items, it)
				}
			}
			for _, x := range s.st.RevisionsOf(id) {
				if x.Status != store.RevApplied || x.Kind == store.RevCreate {
					continue
				}
				at := cmp.Or(x.ModAt, x.Created)
				was, _ := x.Before.AiredEpisodes()
				now, _ := x.After.AiredEpisodes()
				it := feedItem{At: at, Kind: "edit", Icon: "✎", Who: t.Title, WhoHref: titleURL(t),
					Text: "правка: " + cmp.Or(x.Summary, strings.Join(x.Fields, ", ")), Href: titleURL(t) + "history", key: "e" + strconv.FormatInt(x.ID, 10)}
				if now > was {
					it.Kind, it.Icon, it.Href = "episode", "▶", titleURL(t)
					it.Text = Plural(now-was, "вышла", "вышли", "вышло") + " " + strconv.Itoa(now-was) + " " + Plural(now-was, "новая серия", "новые серии", "новых серий") + " · всего " + strconv.Itoa(now)
				}
				items = append(items, it)
			}
		}
	}
	seen := map[string]bool{}
	items = slices.DeleteFunc(items, func(it feedItem) bool {
		dup := seen[it.key]
		seen[it.key] = true
		return dup
	})
	slices.SortStableFunc(items, func(a, b feedItem) int { return b.At.Compare(a.At) })
	return items, rows
}

func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

func (s *Server) feedPage(w http.ResponseWriter, r *http.Request) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back=/feed")
		return
	}
	items, rows := s.feedItems(v, s.st.Following(v.ID()))
	if ns, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); err == nil {
		b := time.Unix(0, ns)
		items = slices.DeleteFunc(items, func(it feedItem) bool { return !it.At.Before(b) })
	}
	d := &feedData{Follows: rows}
	if len(items) > feedPage {
		items = items[:feedPage]
		d.Next = strconv.FormatInt(items[len(items)-1].At.UnixNano(), 10)
	}
	d.Items = items
	s.render(w, r, http.StatusOK, "feed", Page{Title: "Лента подписок", Active: "feed", Crumbs: []Crumb{{Label: "Лента"}}, Data: d})
}
