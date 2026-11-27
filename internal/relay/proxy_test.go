package relay

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// origin answers with its name, the client address it was given and the request body.
func fakeOrigin(t *testing.T, name, secret string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ip := "-"
		if Verify(secret, r.Header.Get(HeaderClient), r.Header.Get(HeaderTime), r.Header.Get(HeaderSig), time.Now()) {
			ip = r.Header.Get(HeaderClient)
		} else if r.Header.Get(HeaderClient) != "" {
			ip = "forged:" + r.Header.Get(HeaderClient)
		}
		io.WriteString(w, name+"|"+ip+"|"+string(b)+"|"+r.Host)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func get(t *testing.T, c *http.Client, url string, h ...string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(h); i += 2 {
		req.Header.Set(h[i], h[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// TestSign: a signature holds for the same secret, address and a fresh time only (CLI_RND §3).
func TestSign(t *testing.T) {
	now := time.Now()
	ts, sig := Sign("k", "203.0.113.7", now)
	if !Verify("k", "203.0.113.7", ts, sig, now.Add(30*time.Second)) {
		t.Fatal("a fresh signature is refused")
	}
	for name, ok := range map[string]bool{
		"other secret": Verify("x", "203.0.113.7", ts, sig, now),
		"other ip":     Verify("k", "203.0.113.8", ts, sig, now),
		"stale":        Verify("k", "203.0.113.7", ts, sig, now.Add(2*time.Minute)),
		"no secret":    Verify("", "203.0.113.7", ts, sig, now),
		"bad time":     Verify("k", "203.0.113.7", "x", sig, now),
	} {
		if ok {
			t.Fatalf("%s: accepted", name)
		}
	}
}

// TestProxyRoundRobinSticky: visitors are spread over the origins and each stays on its node;
// the origin sees its own Host.
func TestProxyRoundRobinSticky(t *testing.T) {
	a, b := fakeOrigin(t, "A", ""), fakeOrigin(t, "B", "")
	p, err := NewProxy([]string{a.URL, strings.TrimPrefix(b.URL, "http://")}, "")
	if err != nil {
		t.Fatal(err)
	}
	ps := httptest.NewServer(p)
	defer ps.Close()
	seen := map[string]int{}
	for i := 0; i < 4; i++ {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		_, first := get(t, c, ps.URL+"/")
		node := first[:1]
		seen[node]++
		for k := 0; k < 3; k++ {
			if _, body := get(t, c, ps.URL+"/x"); body[:1] != node {
				t.Fatalf("visitor moved from %s: %s", node, body)
			}
		}
		if host := first[strings.LastIndex(first, "|")+1:]; host != strings.TrimPrefix(map[string]string{"A": a.URL, "B": b.URL}[node], "http://") {
			t.Fatalf("origin got Host %q", host)
		}
	}
	if seen["A"] != 2 || seen["B"] != 2 {
		t.Fatalf("not round robin: %v", seen)
	}
}

// TestProxyFailover: a dead origin is skipped and the visitor re-pinned; a POST body survives;
// with every origin down the answer is 502.
func TestProxyFailover(t *testing.T) {
	a, b := fakeOrigin(t, "A", ""), fakeOrigin(t, "B", "")
	p, _ := NewProxy([]string{a.URL, b.URL}, "")
	ps := httptest.NewServer(p)
	defer ps.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	_, body := get(t, c, ps.URL+"/")
	alive := b
	if body[:1] == "B" {
		alive = a
		b.Close()
	} else {
		a.Close()
	}
	want := map[*httptest.Server]string{a: "A", b: "B"}[alive]
	res, err := c.Post(ps.URL+"/form", "text/plain", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.HasPrefix(string(got), want+"|-|payload|") {
		t.Fatalf("failover: %q", got)
	}
	if _, body := get(t, c, ps.URL+"/"); body[:1] != want {
		t.Fatalf("not re-pinned: %q", body)
	}
	alive.Close()
	if code, _ := get(t, &http.Client{}, ps.URL+"/"); code != http.StatusBadGateway {
		t.Fatalf("all down: %d", code)
	}
}

// TestProxySignsClient: forged relay headers never pass; with -s the origin gets a valid signed address.
func TestProxySignsClient(t *testing.T) {
	o := fakeOrigin(t, "A", "k")
	plain, _ := NewProxy([]string{o.URL}, "")
	ps := httptest.NewServer(plain)
	defer ps.Close()
	if _, body := get(t, &http.Client{}, ps.URL+"/", HeaderClient, "198.51.100.1", HeaderTime, "1", HeaderSig, "x"); !strings.HasPrefix(body, "A|-|") {
		t.Fatalf("forged headers passed: %q", body)
	}
	signed, _ := NewProxy([]string{o.URL}, "k")
	ss := httptest.NewServer(signed)
	defer ss.Close()
	if _, body := get(t, &http.Client{}, ss.URL+"/", HeaderClient, "198.51.100.1"); !strings.HasPrefix(body, "A|127.0.0.1|") {
		t.Fatalf("signed client: %q", body)
	}
}

// TestPublic: only a 200 marked public, without cookies, may be kept — the second guard after the anonymous fetch.
func TestPublic(t *testing.T) {
	mk := func(code int, cc string, cookie bool) *http.Response {
		r := &http.Response{StatusCode: code, Header: http.Header{}}
		r.Header.Set("Cache-Control", cc)
		if cookie {
			r.Header.Set("Set-Cookie", "csrf=1")
		}
		return r
	}
	if !public(mk(200, "public, max-age=3600", false)) {
		t.Fatal("public refused")
	}
	for name, r := range map[string]*http.Response{
		"private":  mk(200, "private, max-age=3600", false),
		"no-store": mk(200, "public, no-store", false),
		"none":     mk(200, "", false),
		"cookie":   mk(200, "public", true),
		"partial":  mk(206, "public", false),
		"denied":   mk(403, "public", false),
	} {
		if public(r) {
			t.Fatalf("%s kept", name)
		}
	}
}

// TestCacheFetchIsAnonymous: the download that fills the cache carries no visitor cookies and no Range.
func TestCacheFetchIsAnonymous(t *testing.T) {
	var cookie, rng string
	o := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, rng = r.Header.Get("Cookie"), r.Header.Get("Range")
		w.Header().Set("Cache-Control", "public")
		io.WriteString(w, "file body")
	}))
	defer o.Close()
	p, _ := NewProxy([]string{o.URL}, "")
	if _, err := NewCache(p, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	ps := httptest.NewServer(p)
	defer ps.Close()
	code, body := get(t, &http.Client{}, ps.URL+"/media/a/film/video.mp4", "Cookie", "sid=secret", "Range", "bytes=0-3")
	if code != 206 || body != "file" || cookie != "" || rng != "" {
		t.Fatalf("%d %q cookie %q range %q", code, body, cookie, rng)
	}
}
