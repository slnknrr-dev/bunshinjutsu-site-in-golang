// Package auth: password hashing (PBKDF2-SHA256, stdlib), random tokens and
// a small in-memory rate limiter for login / register / reset forms.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Iterations follows the OWASP 2023 recommendation for PBKDF2-HMAC-SHA256.
// Tests lower it to keep them fast.
var Iterations = 600_000

const keyLen = 32

var b64 = base64.RawStdEncoding

// HashPassword returns "pbkdf2-sha256$<iter>$<salt>$<hash>".
func HashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	k, err := pbkdf2.Key(sha256.New, pw, salt, Iterations, keyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", Iterations, b64.EncodeToString(salt), b64.EncodeToString(k)), nil
}

var ErrBadHash = errors.New("auth: malformed password hash")

// CheckPassword compares in constant time. needsRehash is true when the stored
// hash uses fewer iterations than the current setting.
func CheckPassword(stored, pw string) (ok, needsRehash bool, err error) {
	p := strings.Split(stored, "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false, false, ErrBadHash
	}
	iter, err := strconv.Atoi(p[1])
	if err != nil || iter < 1 {
		return false, false, ErrBadHash
	}
	salt, err1 := b64.DecodeString(p[2])
	want, err2 := b64.DecodeString(p[3])
	if err1 != nil || err2 != nil {
		return false, false, ErrBadHash
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	if err != nil {
		return false, false, err
	}
	ok = subtle.ConstantTimeCompare(got, want) == 1
	return ok, ok && iter < Iterations, nil
}

// dummyHash lets login spend the same time for unknown users (no user enumeration by timing).
var dummyOnce sync.Once
var dummy string

func BurnTime(pw string) {
	dummyOnce.Do(func() { dummy, _ = HashPassword("dummy-password") })
	CheckPassword(dummy, pw)
}

// NewToken returns a random URL-safe token and its SHA-256 hex digest
// (the digest is what gets stored).
func NewToken() (token, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token)
}

func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// ---------- rate limiter ----------

// Limiter is a fixed-window counter per key (IP). Good enough for one process.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*bucket
	now    func() time.Time
}

type bucket struct {
	start time.Time
	n     int
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, hits: map[string]*bucket{}, now: time.Now}
}

// Allow records a hit and reports whether the key is still under the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.hits[key]
	if !ok || now.Sub(b.start) >= l.window {
		if len(l.hits) > 10_000 { // drop stale buckets
			for k, v := range l.hits {
				if now.Sub(v.start) >= l.window {
					delete(l.hits, k)
				}
			}
		}
		l.hits[key] = &bucket{start: now, n: 1}
		return true
	}
	b.n++
	return b.n <= l.max
}
