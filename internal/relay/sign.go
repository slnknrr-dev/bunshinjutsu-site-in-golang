// Package relay is the proxy and cache modes of the command line (see CLI_RND §3–§4)
// and the signed client address that serve trusts behind them.
package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

// Headers a relay adds to every request it forwards; incoming copies are dropped.
const (
	HeaderClient = "X-Bunshin-Client"
	HeaderTime   = "X-Bunshin-Time"
	HeaderSig    = "X-Bunshin-Sig"
)

// MaxSkew is how old a signature may be.
const MaxSkew = 60 * time.Second

func mac(secret, ip, ts string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ip + "|" + ts))
	return hex.EncodeToString(m.Sum(nil))
}

// Sign returns the time and signature headers for a client address.
func Sign(secret, ip string, now time.Time) (ts, sig string) {
	ts = strconv.FormatInt(now.Unix(), 10)
	return ts, mac(secret, ip, ts)
}

// Verify reports whether sig was made by Sign with the same secret within MaxSkew.
func Verify(secret, ip, ts, sig string, now time.Time) bool {
	if secret == "" || ip == "" || sig == "" {
		return false
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	if d := now.Sub(time.Unix(sec, 0)); d > MaxSkew || d < -MaxSkew {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(mac(secret, ip, ts)))
}
