// changes.go: GET /changes.json — what is new on the site as a guest sees it, for `bunshinjutsu watch` (CLI_RND §6).
package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

const changesMax = 100

type change struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Who  string    `json:"who"`
	Text string    `json:"text"`
	URL  string    `json:"url"`
}

// changes is the feed (§15) of a guest who follows everything: every title, person, studio and member.
func (s *Server) changes(w http.ResponseWriter, r *http.Request) {
	guest := &Viewer{Role: perm.Guest}
	var all []store.Follow
	for _, t := range s.st.Titles() {
		all = append(all, store.Follow{Target: "t:" + strconv.FormatInt(t.ID, 10)})
	}
	for _, p := range s.st.People() {
		all = append(all, store.Follow{Target: "p:" + p.Slug})
	}
	for _, x := range s.st.Studios() {
		all = append(all, store.Follow{Target: "s:" + x.Slug})
	}
	for _, u := range s.st.Users() {
		if !u.Banned {
			all = append(all, store.Follow{Target: "u:" + strconv.FormatInt(u.ID, 10)})
		}
	}
	items, _ := s.feedItems(guest, all)
	if ns, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64); err == nil {
		after := time.Unix(0, ns)
		items = slices.DeleteFunc(items, func(it feedItem) bool { return !it.At.After(after) })
	}
	if len(items) > changesMax {
		items = items[:changesMax]
	}
	out := make([]change, len(items))
	for i, it := range items {
		out[i] = change{At: it.At, Kind: it.Kind, Who: it.Who, Text: it.Text, URL: s.cfg.BaseURL + it.Href}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}
