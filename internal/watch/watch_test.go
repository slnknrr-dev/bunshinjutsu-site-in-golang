package watch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake /changes.json over a list of events, newest first, honouring ?after=.
type feed struct {
	mu   sync.Mutex
	list []Change
	down bool
}

func (f *feed) add(c Change) {
	f.mu.Lock()
	f.list = append([]Change{c}, f.list...)
	f.mu.Unlock()
}

func (f *feed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down || r.URL.Path != "/changes.json" {
		http.Error(w, "down", 502)
		return
	}
	out := []Change{}
	ns, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	for _, c := range f.list {
		if err != nil || c.At.After(time.Unix(0, ns)) {
			out = append(out, c)
		}
	}
	json.NewEncoder(w).Encode(out)
}

// TestWatch: the first poll prints the last 20 oldest first, then only what is new;
// an error is reported and the watcher carries on (CLI_RND §6).
func TestWatch(t *testing.T) {
	f := &feed{}
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		f.add(Change{At: t0.Add(time.Duration(i) * time.Minute), Kind: "review", Who: "u" + strconv.Itoa(i), Text: "текст\n" + strconv.Itoa(i), URL: "http://x/" + strconv.Itoa(i)})
	}
	ts := httptest.NewServer(f)
	defer ts.Close()
	var out, errs strings.Builder
	w := &Watcher{Origin: strings.TrimPrefix(ts.URL, "http://"), Out: &out, Err: &errs}
	if n, err := w.Poll(context.Background()); err != nil || n != First {
		t.Fatalf("first poll: %d %v", n, err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != First || !strings.Contains(lines[0], "u5  текст 5  http://x/5") || !strings.Contains(lines[First-1], "u24") {
		t.Fatalf("first lines: %q … %q", lines[0], lines[len(lines)-1])
	}
	out.Reset()
	if n, _ := w.Poll(context.Background()); n != 0 || out.Len() != 0 {
		t.Fatalf("nothing new, printed %q", out.String())
	}
	f.add(Change{At: t0.Add(time.Hour), Kind: "episode", Who: "Сериал", Text: "вышла 1 новая серия", URL: "http://x/s"})
	f.add(Change{At: t0.Add(time.Hour + time.Second), Kind: "topic", Who: "u", Text: "новая тема", URL: "http://x/t"})
	if n, _ := w.Poll(context.Background()); n != 2 || !strings.HasSuffix(strings.Split(out.String(), "\n")[0], "http://x/s") {
		t.Fatalf("new events: %q", out.String())
	}

	f.mu.Lock()
	f.down = true
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	go func() {
		time.Sleep(600 * time.Millisecond)
		f.mu.Lock()
		f.down = false
		f.mu.Unlock()
		f.add(Change{At: t0.Add(2 * time.Hour), Kind: "review", Who: "late", Text: "после сбоя", URL: "http://x/l"})
	}()
	out.Reset()
	w.Run(ctx, 200*time.Millisecond)
	if !strings.Contains(errs.String(), "watch:") || !strings.Contains(out.String(), "после сбоя") || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("after an error: out %q err %q", out.String(), errs.String())
	}
}
