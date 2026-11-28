package main

import (
	"runtime"
	"strings"
	"testing"
)

// TestVersionLine: "dev" without a release tag, the tag when set, always the Go version and the target.
func TestVersionLine(t *testing.T) {
	if l := versionLine(); !strings.HasPrefix(l, "bunshinjutsu dev (") || !strings.Contains(l, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("default: %q", l)
	}
	old := version
	defer func() { version = old }()
	version = "v1.2.3"
	if l := versionLine(); !strings.HasPrefix(l, "bunshinjutsu v1.2.3 (") || !strings.Contains(l, runtime.Version()) {
		t.Fatalf("release: %q", l)
	}
}
