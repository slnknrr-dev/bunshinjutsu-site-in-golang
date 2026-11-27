// Package watch polls a site's /changes.json and prints what is new, a line per event
// (CLI_RND §6). Called from cmd/bunshinjutsu watch.
package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/relay"
)

// Change is one event of /changes.json.
type Change struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Who  string    `json:"who"`
	Text string    `json:"text"`
	URL  string    `json:"url"`
}

// First is how many events the first poll prints.
const First = 20

// Watcher remembers the time of the last printed event.
type Watcher struct {
	Origin string
	Client *http.Client
	Out    io.Writer
	Err    io.Writer
	after  time.Time
	primed bool
}

// Poll fetches the events after the last printed one and prints them oldest first.
func (w *Watcher) Poll(ctx context.Context) (int, error) {
	u, err := relay.ParseOrigin(w.Origin)
	if err != nil {
		return 0, err
	}
	q := ""
	if w.primed {
		q = "?after=" + strconv.FormatInt(w.after.UnixNano(), 10)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String()+"/changes.json"+q, nil)
	if err != nil {
		return 0, err
	}
	c := w.Client
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s: %s", req.URL, res.Status)
	}
	var items []Change // newest first
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&items); err != nil {
		return 0, err
	}
	if !w.primed && len(items) > First {
		items = items[:First]
	}
	w.primed = true
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		fmt.Fprintf(w.Out, "%s  %-10s  %s  %s  %s\n", it.At.Local().Format("2006-01-02 15:04"), it.Kind, it.Who, oneLine(it.Text), it.URL)
		if it.At.After(w.after) {
			w.after = it.At
		}
	}
	return len(items), nil
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Run polls every interval until ctx ends; network errors go to Err and the next poll follows.
func (w *Watcher) Run(ctx context.Context, every time.Duration) error {
	for {
		if _, err := w.Poll(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			fmt.Fprintln(w.Err, "watch:", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}
