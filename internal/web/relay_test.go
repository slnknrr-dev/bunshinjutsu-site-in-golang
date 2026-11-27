package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bunshinjutsu/internal/relay"
)

// TestRelayedClientAddress: serve takes the client address from a relay only with a valid
// signature for its own proxy_secret (CLI_RND §3).
func TestRelayedClientAddress(t *testing.T) {
	e := newEnv(t)
	var got string
	h := e.srv.relayed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = clientIP(r) }))
	try := func(secret, ip, signWith string, age time.Duration) string {
		e.srv.cfg.ProxySecret = secret
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "10.0.0.1:5000"
		ts, sig := relay.Sign(signWith, ip, time.Now().Add(-age))
		r.Header.Set(relay.HeaderClient, ip)
		r.Header.Set(relay.HeaderTime, ts)
		r.Header.Set(relay.HeaderSig, sig)
		h.ServeHTTP(httptest.NewRecorder(), r)
		return got
	}
	if ip := try("k", "203.0.113.7", "k", 0); ip != "203.0.113.7" {
		t.Fatalf("signed: %s", ip)
	}
	if ip := try("k", "2001:db8::1", "k", 0); ip != "2001:db8::1" {
		t.Fatalf("signed v6: %s", ip)
	}
	for name, ip := range map[string]string{
		"no secret on the site": try("", "203.0.113.7", "k", 0),
		"other secret":          try("k", "203.0.113.7", "x", 0),
		"stale":                 try("k", "203.0.113.7", "k", 5*time.Minute),
		"not an address":        try("k", "evil", "k", 0),
	} {
		if ip != "10.0.0.1" {
			t.Fatalf("%s: trusted %s", name, ip)
		}
	}
}
