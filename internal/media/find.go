// find.go: where ffmpeg is looked for and what to tell when it is missing (VIDEO_RND §9).
// Called by web.New through Locate; the OS, environment and file system are injectable for tests.
package media

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Bypass as -ffmpeg runs the site without video uploads.
const Bypass = "bypass"

// sys is what the search reads from the machine.
type sys struct {
	goos     string
	getenv   func(string) string
	lookPath func(string) (string, error)
	exists   func(string) bool
	glob     func(string) []string
}

func realSys() sys {
	return sys{goos: runtime.GOOS, getenv: os.Getenv, lookPath: exec.LookPath, exists: fileExists,
		glob: func(p string) []string { m, _ := filepath.Glob(p); return m }}
}

func (s sys) exe(name string) string {
	if s.goos == "windows" {
		return name + ".exe"
	}
	return name
}

func (s sys) join(parts ...string) string {
	if s.goos == "windows" {
		return strings.Join(parts, `\`)
	}
	return strings.Join(parts, "/")
}

// dir is the folder of a path with the separator of the searched system, not of the host.
func (s sys) dir(p string) string {
	sep := "/"
	if s.goos == "windows" {
		sep = `\`
	}
	if i := strings.LastIndex(p, sep); i > 0 {
		return p[:i]
	}
	return "."
}

// places are the known directories of package managers, in order.
func (s sys) places() []string {
	var dirs []string
	add := func(d string) { dirs = append(dirs, d) }
	if s.goos == "windows" {
		local, home := s.getenv("LOCALAPPDATA"), s.getenv("USERPROFILE")
		if local != "" {
			add(s.join(local, "Microsoft", "WinGet", "Links"))
			for _, m := range s.glob(s.join(local, "Microsoft", "WinGet", "Packages", "*FFmpeg*", "*", "bin", "ffmpeg.exe")) {
				add(s.dir(m))
			}
		}
		choco := s.getenv("ChocolateyInstall")
		if choco == "" && s.getenv("ProgramData") != "" {
			choco = s.join(s.getenv("ProgramData"), "chocolatey")
		}
		if choco != "" {
			add(s.join(choco, "bin"))
		}
		scoop := s.getenv("SCOOP")
		if scoop == "" && home != "" {
			scoop = s.join(home, "scoop")
		}
		if scoop != "" {
			add(s.join(scoop, "shims"))
		}
		add(`C:\ffmpeg\bin`)
		if pf := s.getenv("ProgramFiles"); pf != "" {
			add(s.join(pf, "ffmpeg", "bin"))
		}
		return dirs
	}
	dirs = []string{"/usr/bin", "/usr/local/bin", "/snap/bin", "/opt/homebrew/bin", "/home/linuxbrew/.linuxbrew/bin"}
	if home := s.getenv("HOME"); home != "" {
		dirs = append(dirs, home+"/.linuxbrew/bin")
	}
	return append(dirs, "/opt/local/bin")
}

// bundled are ffmpeg copies inside other programs: mentioned, never taken.
func (s sys) bundled() []string {
	if s.goos != "windows" {
		return nil
	}
	var out []string
	for _, pf := range []string{s.getenv("ProgramFiles"), s.getenv("ProgramFiles(x86)")} {
		if pf == "" {
			continue
		}
		for _, pat := range []string{s.join(pf, "*", "bin", "ffmpeg.exe"), s.join(pf, "*", "ffmpeg.exe")} {
			for _, m := range s.glob(pat) {
				if !strings.EqualFold(m, s.join(pf, "ffmpeg", "bin", "ffmpeg.exe")) {
					out = append(out, m)
				}
			}
		}
	}
	return out
}

// installHint is the install command for the first package manager present.
func (s sys) installHint() string {
	type pm struct{ bin, cmd string }
	var list []pm
	switch s.goos {
	case "windows":
		list = []pm{{"winget", "winget install Gyan.FFmpeg"}, {"choco", "choco install ffmpeg"}, {"scoop", "scoop install ffmpeg"}}
	case "darwin":
		list = []pm{{"brew", "brew install ffmpeg"}, {"port", "sudo port install ffmpeg"}}
	default:
		list = []pm{{"apt-get", "sudo apt install ffmpeg"}, {"dnf", "sudo dnf install ffmpeg-free   # полный ffmpeg — из RPM Fusion"},
			{"yum", "sudo yum install ffmpeg"}, {"pacman", "sudo pacman -S ffmpeg"}, {"zypper", "sudo zypper install ffmpeg"},
			{"apk", "sudo apk add ffmpeg"}, {"brew", "brew install ffmpeg"}, {"nix-env", "nix-env -iA nixpkgs.ffmpeg"}}
	}
	for _, p := range list {
		if _, err := s.lookPath(p.bin); err == nil {
			return p.cmd
		}
	}
	return ""
}

// find returns the ffmpeg to use and the places it looked in.
func (s sys) find(explicit string) (string, []string, error) {
	if explicit != "" {
		if s.exists(explicit) {
			return explicit, nil, nil
		}
		if p, err := s.lookPath(explicit); err == nil {
			return p, nil, nil
		}
		return "", []string{explicit}, fmt.Errorf("ffmpeg не найден по пути %s", explicit)
	}
	if p, err := s.lookPath("ffmpeg"); err == nil {
		return p, nil, nil
	}
	looked := []string{"PATH"}
	for _, d := range s.places() {
		p := s.join(d, s.exe("ffmpeg"))
		if s.exists(p) {
			return p, nil, nil
		}
		looked = append(looked, d)
	}
	return "", looked, errors.New("ffmpeg не найден")
}

// advice is what follows a failure: where we looked, how to install, how to point at it, how to bypass.
func (s sys) advice(looked []string) string {
	var b strings.Builder
	if len(looked) > 0 {
		b.WriteString("\n  искали: " + strings.Join(looked, ", "))
	}
	if h := s.installHint(); h != "" {
		b.WriteString("\n  установите: " + h)
	} else {
		b.WriteString("\n  установите ffmpeg: https://ffmpeg.org/download.html")
	}
	example := "/usr/local/bin/ffmpeg"
	if s.goos == "windows" {
		example = `C:\ffmpeg\bin\ffmpeg.exe`
	}
	b.WriteString("\n  или укажите путь: bunshinjutsu serve -ffmpeg \"" + example + "\"  (или ffmpeg = … в .kujojotaro)")
	for _, p := range s.bundled() {
		b.WriteString("\n  есть ffmpeg в составе другой программы: -ffmpeg \"" + p + "\"")
	}
	b.WriteString("\n  или без загрузки видео: bunshinjutsu serve -ffmpeg " + Bypass)
	return b.String()
}

// Locate finds and checks ffmpeg; the error says what to do about it.
func Locate(explicit string) (Tools, error) { return realSys().locate(explicit) }

func (s sys) locate(explicit string) (Tools, error) {
	path, looked, err := s.find(explicit)
	if err != nil {
		return Tools{}, fmt.Errorf("%w%s", err, s.advice(looked))
	}
	t, err := Detect(path)
	if err != nil {
		return Tools{}, fmt.Errorf("%s: %w%s", path, err, s.advice(nil))
	}
	return t, nil
}
