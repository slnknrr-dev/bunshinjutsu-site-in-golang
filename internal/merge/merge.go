// Package merge moves the files of media/ between a cache mirror and a site's data root
// in either direction (CLI_RND §5). Called from cmd/bunshinjutsu merge.
package merge

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Result counts what happened to each file of FROM/media.
type Result struct {
	Copied, Same, Conflicts, Replaced, Skipped int
}

func (r Result) String() string {
	return fmt.Sprintf("скопировано %d, одинаковых %d, конфликтов %d, заменено %d, пропущено %d",
		r.Copied, r.Same, r.Conflicts, r.Replaced, r.Skipped)
}

// Options: Dry only reports; Force replaces files that differ.
type Options struct {
	Dry, Force bool
	Out        io.Writer // one line per copied, replaced or conflicting file
}

// Merge copies FROM/media/** into TO/media/**. db/, outbox/ and the cache's x/ are never touched.
func Merge(from, to string, o Options) (Result, error) {
	var res Result
	if o.Out == nil {
		o.Out = io.Discard
	}
	src := filepath.Join(from, "media")
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return res, fmt.Errorf("в %s нет папки media", from)
	}
	dst := filepath.Join(to, "media")
	if a, _ := filepath.Abs(src); a != "" {
		if b, _ := filepath.Abs(dst); a == b {
			return res, errors.New("FROM и TO — одна и та же папка")
		}
	}
	if !o.Dry {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return res, err
		}
	}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		show := filepath.ToSlash(rel)
		// links could point outside media/, unfinished downloads are not files yet
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".part-") || !local(rel) {
			res.Skipped++
			return nil
		}
		target := filepath.Join(dst, rel)
		ti, err := os.Lstat(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintln(o.Out, "+", show)
			res.Copied++
			if o.Dry {
				return nil
			}
			return copyFile(p, target)
		case err != nil:
			return err
		case !ti.Mode().IsRegular():
			fmt.Fprintln(o.Out, "!", show, "(в TO не обычный файл)")
			res.Conflicts++
			return nil
		}
		same, err := equal(p, target)
		if err != nil {
			return err
		}
		if same {
			res.Same++
			return nil
		}
		if !o.Force {
			fmt.Fprintln(o.Out, "!", show)
			res.Conflicts++
			return nil
		}
		fmt.Fprintln(o.Out, "~", show)
		res.Replaced++
		if o.Dry {
			return nil
		}
		return copyFile(p, target)
	})
	return res, err
}

// local reports whether a relative path stays inside its root.
func local(rel string) bool {
	return filepath.IsLocal(rel) && !strings.ContainsAny(filepath.ToSlash(rel), ":\\")
}

func equal(a, b string) (bool, error) {
	sa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if sa.Size() != sb.Size() {
		return false, nil
	}
	ha, err := hash(a)
	if err != nil {
		return false, err
	}
	hb, err := hash(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(ha, hb), nil
}

func hash(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// copyFile writes through a temporary file and a rename: a reader never sees half a file.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".part-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if st, serr := in.Stat(); serr == nil {
			os.Chtimes(tmp.Name(), st.ModTime(), st.ModTime())
		}
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
