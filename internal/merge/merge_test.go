package merge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(root, rel string) string {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "<none>"
	}
	return string(b)
}

// TestMerge: new files are copied, equal ones left, different ones reported until -force;
// -n changes nothing; only media/ moves (CLI_RND §5).
func TestMerge(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, from, "media/a/film/video.mp4", "AAAA")
	put(t, from, "media/b/s1e1/seg1.m4s", "same")
	put(t, from, "media/c/s1e1/master.m3u8", "new")
	put(t, from, "media/c/s1e1/.part-123", "half")
	put(t, from, "x/0123.svg", "cache only")
	put(t, from, "db/journal.log", "private")
	put(t, to, "media/b/s1e1/seg1.m4s", "same")
	put(t, to, "media/c/s1e1/master.m3u8", "old")

	var out strings.Builder
	res, err := Merge(from, to, Options{Dry: true, Out: &out})
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 1 || res.Same != 1 || res.Conflicts != 1 || res.Skipped != 1 || read(to, "media/a/film/video.mp4") != "<none>" {
		t.Fatalf("dry run: %v %q", res, out.String())
	}

	out.Reset()
	res, err = Merge(from, to, Options{Out: &out})
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 1 || res.Conflicts != 1 || read(to, "media/a/film/video.mp4") != "AAAA" || read(to, "media/c/s1e1/master.m3u8") != "old" {
		t.Fatalf("merge: %v", res)
	}
	if !strings.Contains(out.String(), "+ a/film/video.mp4") || !strings.Contains(out.String(), "! c/s1e1/master.m3u8") {
		t.Fatalf("report: %q", out.String())
	}
	for _, rel := range []string{"x/0123.svg", "db/journal.log", "media/c/s1e1/.part-123"} {
		if read(to, rel) != "<none>" {
			t.Fatalf("%s moved", rel)
		}
	}

	res, _ = Merge(from, to, Options{Force: true})
	if res.Replaced != 1 || res.Copied != 0 || read(to, "media/c/s1e1/master.m3u8") != "new" {
		t.Fatalf("force: %v", res)
	}
	if res, _ := Merge(from, to, Options{}); res.Same != 3 || res.Copied+res.Conflicts+res.Replaced != 0 {
		t.Fatalf("second pass: %v", res)
	}

	// the other way round: from the site into an empty mirror
	back := t.TempDir()
	if res, err := Merge(to, back, Options{}); err != nil || res.Copied != 3 || read(back, "media/c/s1e1/master.m3u8") != "new" {
		t.Fatalf("back: %v %v", res, err)
	}
	if _, err := Merge(t.TempDir(), to, Options{}); err == nil {
		t.Fatal("FROM without media/ accepted")
	}
	if _, err := Merge(to, to, Options{}); err == nil {
		t.Fatal("FROM = TO accepted")
	}
}
