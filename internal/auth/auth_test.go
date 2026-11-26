package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPasswordRoundTrip(t *testing.T) {
	Iterations = 1000
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "pbkdf2-sha256$1000$") {
		t.Fatalf("format: %s", h)
	}
	if ok, rehash, _ := CheckPassword(h, "correct horse"); !ok || rehash {
		t.Fatal("good password rejected")
	}
	if ok, _, _ := CheckPassword(h, "wrong"); ok {
		t.Fatal("bad password accepted")
	}
	h2, _ := HashPassword("correct horse")
	if h == h2 {
		t.Fatal("salt not random")
	}
	Iterations = 2000
	if _, rehash, _ := CheckPassword(h, "correct horse"); !rehash {
		t.Fatal("expected rehash after raising iterations")
	}
	if _, _, err := CheckPassword("md5$x", "a"); err != ErrBadHash {
		t.Fatal("malformed hash accepted")
	}
}

func TestTokenHash(t *testing.T) {
	tok, h := NewToken()
	if len(tok) < 40 || HashToken(tok) != h || strings.Contains(h, tok) {
		t.Fatal("bad token")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	if !l.Allow("ip") || !l.Allow("ip") || l.Allow("ip") {
		t.Fatal("limit not enforced")
	}
	if !l.Allow("other") {
		t.Fatal("keys must be independent")
	}
	now = now.Add(time.Minute)
	if !l.Allow("ip") {
		t.Fatal("window did not reset")
	}
}
