// cache.go: the cache mode — a proxy that lazily keeps public files on disk and serves
// them with Range (CLI_RND §4). Pages are never stored.
package relay

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// prefixes of the paths whose public answers are kept
var cachedPrefixes = []string{"/media/", "/poster/", "/static/"}

// types the standard table may not know (the same as the site's /media)
var fileTypes = map[string]string{
	".m3u8": "application/vnd.apple.mpegurl",
	".m4s":  "video/iso.segment",
	".mp4":  "video/mp4",
	".m4a":  "audio/mp4",
	".webm": "video/webm",
	".vtt":  "text/vtt; charset=utf-8",
	".svg":  "image/svg+xml",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
}

// Cache keeps public files of the origins under a directory.
type Cache struct {
	dir string
	mu  sync.Mutex
	run map[string]*load // one download per file
}

type load struct {
	done chan struct{}
	ok   bool
}

// NewCache turns p into the cache mode, keeping files under dir.
func NewCache(p *Proxy, dir string) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	c := &Cache{dir: dir, run: map[string]*load{}}
	p.cache = c
	return c, nil
}

// File maps a request path to its file: /media/… keeps the site's layout (merge moves it),
// the rest goes to x/<sha256 of the path and query><ext>. ok is false for paths it does not keep.
func (c *Cache) File(p, rawQuery string) (string, bool) {
	keep := false
	for _, pre := range cachedPrefixes {
		keep = keep || strings.HasPrefix(p, pre)
	}
	if !keep || strings.ContainsAny(p, "\\:\x00") {
		return "", false
	}
	clean := path.Clean(p)
	if clean != p || strings.Contains(clean, "/../") {
		return "", false
	}
	if rest, ok := strings.CutPrefix(clean, "/media/"); ok {
		if rawQuery != "" || rest == "" {
			return "", false
		}
		return filepath.Join(c.dir, "media", filepath.FromSlash(rest)), true
	}
	sum := sha256.Sum256([]byte(p + "?" + rawQuery))
	return filepath.Join(c.dir, "x", hex.EncodeToString(sum[:16])+path.Ext(p)), true
}

// serve answers from disk, loading the file first if needed; false sends the request to an origin.
func (c *Cache) serve(w http.ResponseWriter, r *http.Request, p *Proxy) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	file, ok := c.File(r.URL.Path, r.URL.RawQuery)
	if !ok {
		return false
	}
	state := "hit"
	if _, err := os.Stat(file); err != nil {
		if !c.load(r, p, file) {
			return false
		}
		state = "miss"
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return false
	}
	ext := path.Ext(r.URL.Path)
	ct := fileTypes[ext]
	if ct == "" {
		ct = mime.TypeByExtension(ext)
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Bunshin-Cache", state)
	http.ServeContent(w, r, "", st.ModTime(), f)
	return true
}

// load downloads a file once, however many visitors ask for it at the same time.
func (c *Cache) load(r *http.Request, p *Proxy, file string) bool {
	c.mu.Lock()
	if l, ok := c.run[file]; ok {
		c.mu.Unlock()
		<-l.done
		return l.ok
	}
	l := &load{done: make(chan struct{})}
	c.run[file] = l
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.run, file)
		c.mu.Unlock()
		close(l.done)
	}()
	err := c.download(r, p, file)
	if err != nil && !errors.Is(err, errNotPublic) {
		slog.Warn("cache: download failed", "path", r.URL.Path, "err", err)
	}
	l.ok = err == nil
	return l.ok
}

var errNotPublic = errors.New("not a public answer")

// public reports whether an origin's answer may be kept for everyone.
func public(res *http.Response) bool {
	if res.StatusCode != http.StatusOK || len(res.Header.Values("Set-Cookie")) > 0 {
		return false
	}
	cc := strings.ToLower(res.Header.Get("Cache-Control"))
	return strings.Contains(cc, "public") && !strings.Contains(cc, "private") && !strings.Contains(cc, "no-store")
}

func (c *Cache) download(r *http.Request, p *Proxy, file string) error {
	res, err := p.fetch(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if !public(res) {
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		return errNotPublic
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".part-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, res.Body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && res.ContentLength >= 0 {
		if st, serr := os.Stat(tmp.Name()); serr != nil || st.Size() != res.ContentLength {
			err = errors.New("short body")
		}
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
