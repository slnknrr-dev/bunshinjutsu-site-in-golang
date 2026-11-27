package media

import (
	"errors"
	"path"
	"strings"
	"testing"
)

// fakeSys is a machine with the given OS, environment, files and commands on PATH.
func fakeSys(goos string, env map[string]string, files []string, onPath ...string) sys {
	has := map[string]bool{}
	for _, f := range files {
		has[strings.ToLower(f)] = true
	}
	return sys{
		goos:   goos,
		getenv: func(k string) string { return env[k] },
		lookPath: func(name string) (string, error) {
			for _, p := range onPath {
				if p == name {
					return "/fake/bin/" + name, nil
				}
			}
			return "", errors.New("not found")
		},
		exists: func(p string) bool { return has[strings.ToLower(p)] },
		glob: func(pat string) []string {
			var out []string
			sep := "/"
			if goos == "windows" {
				sep = `\`
			}
			for _, f := range files {
				// path.Match works with "/"; compare with the separator swapped
				if ok, _ := path.Match(strings.ReplaceAll(strings.ToLower(pat), sep, "/"), strings.ReplaceAll(strings.ToLower(f), sep, "/")); ok {
					out = append(out, f)
				}
			}
			return out
		},
	}
}

var winEnv = map[string]string{
	"LOCALAPPDATA": `C:\Users\u\AppData\Local`, "USERPROFILE": `C:\Users\u`, "ProgramData": `C:\ProgramData`, "ProgramFiles": `C:\Program Files`,
}

// TestFindFFmpeg: PATH first, then the package managers' places; an explicit path wins (VIDEO_RND §9).
func TestFindFFmpeg(t *testing.T) {
	for _, c := range []struct {
		name, goos string
		env        map[string]string
		files      []string
		onPath     []string
		explicit   string
		want       string
	}{
		{"PATH", "windows", winEnv, nil, []string{"ffmpeg"}, "", "/fake/bin/ffmpeg"},
		{"winget link, PATH not refreshed", "windows", winEnv, []string{`C:\Users\u\AppData\Local\Microsoft\WinGet\Links\ffmpeg.exe`}, nil, "", `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\ffmpeg.exe`},
		{"winget package", "windows", winEnv, []string{`C:\Users\u\AppData\Local\Microsoft\WinGet\Packages\Gyan.FFmpeg_Microsoft.Winget.Source_8wekyb3d8bbwe\ffmpeg-8.0-full_build\bin\ffmpeg.exe`}, nil, "", `C:\Users\u\AppData\Local\Microsoft\WinGet\Packages\Gyan.FFmpeg_Microsoft.Winget.Source_8wekyb3d8bbwe\ffmpeg-8.0-full_build\bin\ffmpeg.exe`},
		{"chocolatey", "windows", winEnv, []string{`C:\ProgramData\chocolatey\bin\ffmpeg.exe`}, nil, "", `C:\ProgramData\chocolatey\bin\ffmpeg.exe`},
		{"scoop", "windows", winEnv, []string{`C:\Users\u\scoop\shims\ffmpeg.exe`}, nil, "", `C:\Users\u\scoop\shims\ffmpeg.exe`},
		{"homebrew on a mac", "darwin", map[string]string{"HOME": "/Users/u"}, []string{"/opt/homebrew/bin/ffmpeg"}, nil, "", "/opt/homebrew/bin/ffmpeg"},
		{"snap", "linux", map[string]string{"HOME": "/home/u"}, []string{"/snap/bin/ffmpeg"}, nil, "", "/snap/bin/ffmpeg"},
		{"explicit", "linux", nil, []string{"/opt/ff/ffmpeg", "/usr/bin/ffmpeg"}, nil, "/opt/ff/ffmpeg", "/opt/ff/ffmpeg"},
	} {
		got, _, err := fakeSys(c.goos, c.env, c.files, c.onPath...).find(c.explicit)
		if err != nil || got != c.want {
			t.Fatalf("%s: %q %v", c.name, got, err)
		}
	}
	if _, looked, err := fakeSys("linux", nil, []string{"/usr/bin/ffmpeg"}).find("/opt/missing/ffmpeg"); err == nil || len(looked) != 1 {
		t.Fatal("a wrong explicit path must not fall back to the search")
	}
}

// TestFFmpegAdvice: the install command follows the package manager at hand; bundled copies are named, not taken.
func TestFFmpegAdvice(t *testing.T) {
	for _, c := range []struct {
		goos   string
		onPath []string
		want   string
	}{
		{"windows", []string{"winget", "choco"}, "winget install Gyan.FFmpeg"},
		{"windows", []string{"choco"}, "choco install ffmpeg"},
		{"windows", []string{"scoop"}, "scoop install ffmpeg"},
		{"linux", []string{"apt-get"}, "sudo apt install ffmpeg"},
		{"linux", []string{"dnf"}, "sudo dnf install ffmpeg-free"},
		{"linux", []string{"pacman"}, "sudo pacman -S ffmpeg"},
		{"linux", []string{"apk"}, "sudo apk add ffmpeg"},
		{"darwin", []string{"brew"}, "brew install ffmpeg"},
		{"linux", nil, "https://ffmpeg.org/download.html"},
	} {
		s := fakeSys(c.goos, winEnv, nil, c.onPath...)
		_, err := s.locate("")
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "-ffmpeg bypass") || !strings.Contains(err.Error(), "искали: PATH") {
			t.Fatalf("%s %v: %v", c.goos, c.onPath, err)
		}
	}
	krita := `C:\Program Files\Krita (x64)\bin\ffmpeg.exe`
	s := fakeSys("windows", winEnv, []string{krita}, "winget")
	if p, _, err := s.find(""); err == nil {
		t.Fatalf("a bundled copy was taken: %s", p)
	}
	if _, err := s.locate(""); err == nil || !strings.Contains(err.Error(), `-ffmpeg "`+krita+`"`) {
		t.Fatalf("the bundled copy is not named: %v", err)
	}
}
