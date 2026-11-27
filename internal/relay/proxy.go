// proxy.go: the proxy mode — round robin over origins, skipping dead ones,
// with a sticky node cookie for sessions (CLI_RND §3). Called from cmd/bunshinjutsu.
package relay

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// NodeCookie pins a visitor to one origin: accounts live in each origin's own database.
const NodeCookie = "bj_node"

// DeadFor is how long an origin that refused a connection is skipped.
const DeadFor = 30 * time.Second

type origin struct {
	url   *url.URL
	rp    *httputil.ReverseProxy
	mu    sync.Mutex
	until time.Time // dead until
}

func (o *origin) alive(now time.Time) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return !now.Before(o.until)
}

func (o *origin) kill(now time.Time) {
	o.mu.Lock()
	o.until = now.Add(DeadFor)
	o.mu.Unlock()
}

// Proxy forwards requests to one or more origins.
type Proxy struct {
	origins []*origin
	secret  string
	next    atomic.Uint64
	now     func() time.Time
	client  *http.Client // anonymous fetches of the cache
	cache   *Cache       // nil in the proxy mode
}

// ParseOrigin accepts "http(s)://host:port" or "host:port".
func ParseOrigin(s string) (*url.URL, error) {
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("origin %q: want http(s)://host:port", s)
	}
	u.Path, u.RawQuery, u.Fragment = strings.TrimRight(u.Path, "/"), "", ""
	return u, nil
}

// NewProxy builds a proxy; secret may be empty (no signed client address).
func NewProxy(origins []string, secret string) (*Proxy, error) {
	if len(origins) == 0 {
		return nil, errors.New("proxy: at least one origin")
	}
	p := &Proxy{secret: secret, now: time.Now, client: &http.Client{Timeout: 10 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for _, s := range origins {
		u, err := ParseOrigin(s)
		if err != nil {
			return nil, err
		}
		o := &origin{url: u}
		o.rp = &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(u)
				pr.SetXForwarded()
				pr.Out.Host = u.Host
			},
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				// only reached when the request could not be retried: report and mark the node
				slog.Warn("origin failed", "origin", u.Host, "err", err)
				o.kill(p.now())
				http.Error(w, "узел недоступен", http.StatusBadGateway)
			},
			ModifyResponse: func(res *http.Response) error {
				res.Header.Set("X-Bunshin-Node", u.Host)
				return nil
			},
		}
		p.origins = append(p.origins, o)
	}
	return p, nil
}

// pick returns the sticky node if it is alive, else the next alive one by round robin.
func (p *Proxy) pick(r *http.Request, skip map[int]bool) (int, bool) {
	now := p.now()
	if c, err := r.Cookie(NodeCookie); err == nil {
		if i, err := strconv.Atoi(c.Value); err == nil && i >= 0 && i < len(p.origins) && !skip[i] && p.origins[i].alive(now) {
			return i, true
		}
	}
	n := len(p.origins)
	start := int(p.next.Add(1) - 1)
	for k := 0; k < n; k++ {
		i := (start + k) % n
		if !skip[i] && p.origins[i].alive(now) {
			return i, false
		}
	}
	return -1, false
}

// clean drops client-supplied relay headers and adds signed ones.
func (p *Proxy) clean(r *http.Request) {
	r.Header.Del(HeaderClient)
	r.Header.Del(HeaderTime)
	r.Header.Del(HeaderSig)
	if p.secret == "" {
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	ts, sig := Sign(p.secret, ip, p.now())
	r.Header.Set(HeaderClient, ip)
	r.Header.Set(HeaderTime, ts)
	r.Header.Set(HeaderSig, sig)
}

// probe checks that a node accepts connections; a failed dial marks it dead.
func (p *Proxy) probe(i int) bool {
	c, err := net.DialTimeout("tcp", p.origins[i].url.Host, 2*time.Second)
	if err != nil {
		p.origins[i].kill(p.now())
		return false
	}
	c.Close()
	return true
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.clean(r)
	if p.cache != nil && p.cache.serve(w, r, p) {
		return
	}
	skip := map[int]bool{}
	for {
		i, sticky := p.pick(r, skip)
		if i < 0 {
			http.Error(w, "все узлы недоступны", http.StatusBadGateway)
			return
		}
		// a dead node is found before the body is consumed, so the request can go elsewhere
		if !p.probe(i) {
			skip[i] = true
			continue
		}
		if !sticky {
			http.SetCookie(w, &http.Cookie{Name: NodeCookie, Value: strconv.Itoa(i), Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		p.origins[i].rp.ServeHTTP(w, r)
		return
	}
}

// fetch makes an anonymous GET (no cookies, no Range) to the first alive origin; used by the cache.
func (p *Proxy) fetch(r *http.Request) (*http.Response, error) {
	skip := map[int]bool{}
	for {
		i, _ := p.pick(&http.Request{Header: http.Header{}}, skip)
		if i < 0 {
			return nil, errors.New("all origins are down")
		}
		if !p.probe(i) {
			skip[i] = true
			continue
		}
		u := *p.origins[i].url
		u.Path += r.URL.Path
		u.RawQuery = r.URL.RawQuery
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		for _, h := range []string{HeaderClient, HeaderTime, HeaderSig} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		return p.client.Do(req)
	}
}
