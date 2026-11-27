// Package media turns uploaded files into HLS (fMP4) renditions, audio tracks and WebVTT
// with an external ffmpeg, and writes master.m3u8 (VIDEO_RND §3–§4). Called by the upload worker in web.
package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Tools are the ffmpeg and ffprobe binaries and what this build can encode.
type Tools struct {
	FFmpeg, FFprobe string
	H264            string // libx264 | libopenh264 | ""
	WebMVideo       string // libvpx-vp9 | libvpx | ""
	WebMAudio       string // libopus | opus | ""
}

// ErrNoFFmpeg: video processing is off until ffmpeg is configured.
var ErrNoFFmpeg = errors.New("ffmpeg не найден: задайте -ffmpeg или ffmpeg в .kujojotaro")

// Detect checks the binaries and reads the encoder list. ffprobe is looked up next to ffmpeg.
func Detect(ffmpeg string) (Tools, error) {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	path, err := exec.LookPath(ffmpeg)
	if err != nil {
		return Tools{}, ErrNoFFmpeg
	}
	t := Tools{FFmpeg: path}
	probe := "ffprobe"
	if runtime.GOOS == "windows" {
		probe += ".exe"
	}
	if p := filepath.Join(filepath.Dir(path), probe); fileExists(p) {
		t.FFprobe = p
	} else if p, err := exec.LookPath("ffprobe"); err == nil {
		t.FFprobe = p
	} else {
		return Tools{}, fmt.Errorf("ffprobe не найден рядом с %s", path)
	}
	out, err := exec.Command(path, "-hide_banner", "-encoders").Output()
	if err != nil {
		return Tools{}, fmt.Errorf("ffmpeg -encoders: %w", err)
	}
	has := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) >= 2 && len(f[0]) == 6 {
			has[f[1]] = true
		}
	}
	for _, e := range []string{"libx264", "libopenh264"} {
		if has[e] && t.H264 == "" {
			t.H264 = e
		}
	}
	for _, e := range []string{"libvpx-vp9", "libvpx"} {
		if has[e] && t.WebMVideo == "" {
			t.WebMVideo = e
		}
	}
	for _, e := range []string{"libopus", "opus"} {
		if has[e] && t.WebMAudio == "" {
			t.WebMAudio = e
		}
	}
	if t.H264 == "" || !has["aac"] {
		return Tools{}, errors.New("в сборке ffmpeg нет кодировщика H.264 (libx264 / libopenh264) или aac")
	}
	return t, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// Info is what ffprobe tells about a source file.
type Info struct {
	Duration      float64
	Width, Height int
	Video, Audio  bool
}

// Probe reads the duration, the first video stream's size and whether there is sound.
func (t Tools) Probe(ctx context.Context, file string) (Info, error) {
	out, err := exec.CommandContext(ctx, t.FFprobe, "-v", "error", "-of", "json",
		"-show_entries", "format=duration:stream=codec_type,width,height", file).Output()
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe: файл не читается как видео или звук")
	}
	var p struct {
		Format  struct{ Duration string }
		Streams []struct {
			CodecType     string `json:"codec_type"`
			Width, Height int
		}
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return Info{}, err
	}
	var in Info
	in.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	for _, s := range p.Streams {
		switch s.CodecType {
		case "video":
			if !in.Video && s.Width > 0 {
				in.Video, in.Width, in.Height = true, s.Width, s.Height
			}
		case "audio":
			in.Audio = true
		}
	}
	return in, nil
}

// run executes ffmpeg; progress gets the encoded seconds. The last lines of stderr explain a failure.
func (t Tools) run(ctx context.Context, progress func(sec float64), args ...string) error {
	full := append([]string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "error", "-progress", "pipe:1", "-y"}, args...)
	cmd := exec.CommandContext(ctx, t.FFmpeg, full...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok && progress != nil {
			if us, err := strconv.ParseInt(v, 10, 64); err == nil && us > 0 {
				progress(float64(us) / 1e6)
			}
		}
	}
	io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if lines := strings.Split(msg, "\n"); len(lines) > 3 {
			msg = strings.Join(lines[len(lines)-3:], "\n")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %v: %s", err, msg)
	}
	return nil
}
