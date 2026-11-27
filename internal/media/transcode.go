// transcode.go: the quality ladder and the jobs — a video, a dub, subtitles (VIDEO_RND §3–§4).
package media

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Steps of the ladder and their video bit rates.
var Steps = []int{144, 240, 360, 480, 720, 1080}

var bitrate = map[int]string{144: "150k", 240: "300k", 360: "700k", 480: "1200k", 720: "2500k", 1080: "4500k"}

// SegmentSeconds: segment length and the forced keyframe interval, the same for every quality.
const SegmentSeconds = 6

// Options are serve's -min, -max, -lazy, -j, -k and -webm.
type Options struct {
	Min, Max                int
	Lazy, Juice, Keep, WebM bool
}

// HLS reports whether HLS is made at all: -j alone makes only the single file.
func (o Options) HLS() bool { return !o.Juice || o.Keep }

// Ladder is the qualities for a source of height h: the steps within [min, max] not above h;
// a source below every step gets its own height.
func Ladder(min, max, h int) []int {
	if max == 0 {
		max = 1080
	}
	var out []int
	for _, s := range Steps {
		if s >= min && s <= max && s <= h {
			out = append(out, s)
		}
	}
	if len(out) == 0 && h > 0 {
		out = []int{h &^ 1}
	}
	return out
}

func rate(h int) string {
	if r, ok := bitrate[h]; ok {
		return r
	}
	return strconv.Itoa(max(100, h*2)) + "k"
}

// hlsArgs are the muxer settings shared by every track. Paths go with forward slashes:
// ffmpeg on Windows puts init.mp4 next to the playlist only if it can find the directory in the path.
func hlsArgs(dir string) []string {
	return []string{"-f", "hls", "-hls_time", strconv.Itoa(SegmentSeconds), "-hls_playlist_type", "vod",
		"-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4",
		"-hls_segment_filename", filepath.ToSlash(filepath.Join(dir, "seg_%03d.m4s")), filepath.ToSlash(filepath.Join(dir, "index.m3u8"))}
}

// into builds a track in a temporary directory next to its place and swaps it in.
func into(final string, build func(tmp string) error) error {
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(final), ".tmp-")
	if err != nil {
		return err
	}
	if err := build(tmp); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	old := final + ".old"
	os.RemoveAll(old)
	if err := os.Rename(final, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Rename(old, final)
		os.RemoveAll(tmp)
		return err
	}
	os.RemoveAll(old)
	return nil
}

// Rendition encodes one video quality (no sound) of src into <part>/video/<h>p.
func (t Tools) Rendition(ctx context.Context, src, part string, h int, progress func(float64)) error {
	return into(filepath.Join(part, "video", strconv.Itoa(h)+"p"), func(dir string) error {
		args := []string{"-i", src, "-map", "0:v:0", "-an", "-sn", "-vf", "scale=-2:" + strconv.Itoa(h), "-pix_fmt", "yuv420p",
			"-c:v", t.H264, "-b:v", rate(h), "-maxrate", rate(h), "-bufsize", rate(h),
			"-force_key_frames", "expr:gte(t,n_forced*" + strconv.Itoa(SegmentSeconds) + ")"}
		return t.run(ctx, progress, append(args, hlsArgs(dir)...)...)
	})
}

// Audio encodes the sound of src into <part>/audio/<id> as AAC fMP4 segments.
func (t Tools) Audio(ctx context.Context, src, part, id string, m Meta, progress func(float64)) error {
	return into(filepath.Join(part, "audio", id), func(dir string) error {
		args := []string{"-i", src, "-map", "0:a:0", "-vn", "-sn", "-c:a", "aac", "-b:a", "128k", "-ac", "2"}
		if err := t.run(ctx, progress, append(args, hlsArgs(dir)...)...); err != nil {
			return err
		}
		return writeMeta(dir, m)
	})
}

// Single writes the one-file version (-j): video.mp4, or video.webm with -webm.
func (t Tools) Single(ctx context.Context, src, part string, h int, webm bool, progress func(float64)) error {
	name, args := "video.mp4", []string{"-c:v", t.H264, "-b:v", rate(h), "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", "-ac", "2", "-movflags", "+faststart"}
	if webm {
		if t.WebMVideo == "" || t.WebMAudio == "" {
			return errors.New("в сборке ffmpeg нет кодировщика VP9 / VP8 или Opus для -webm")
		}
		name, args = "video.webm", []string{"-c:v", t.WebMVideo, "-b:v", rate(h), "-c:a", t.WebMAudio, "-b:a", "128k"}
	}
	if err := os.MkdirAll(part, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(part, ".tmp-"+name)
	full := append([]string{"-i", src, "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-vf", "scale=-2:" + strconv.Itoa(h)}, args...)
	if err := t.run(ctx, progress, append(full, "-f", strings.TrimPrefix(filepath.Ext(name), "."), tmp)...); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, filepath.Join(part, name))
}

// Plan is what Video will make for a source.
type Plan struct {
	Info     Info
	Heights  []int // HLS qualities made now
	Deferred []int // made later on the first view (-lazy)
	Single   int   // height of the one-file version, 0 = none
}

// PlanVideo decides the work for a source under the options.
func PlanVideo(in Info, o Options) Plan {
	p := Plan{Info: in}
	l := Ladder(o.Min, o.Max, in.Height)
	if o.HLS() {
		p.Heights = l
		if o.Lazy && len(l) > 1 {
			p.Heights, p.Deferred = l[:1], l[1:]
		}
	}
	if o.Juice && len(l) > 0 {
		p.Single = l[len(l)-1]
	}
	return p
}

// Video makes a part from an uploaded video: the qualities of the plan, its sound as "orig",
// the single file with -j, then master.m3u8. progress gets 0…1.
func (t Tools) Video(ctx context.Context, src, part string, o Options, progress func(float64)) (Plan, error) {
	in, err := t.Probe(ctx, src)
	if err != nil {
		return Plan{}, err
	}
	if !in.Video {
		return Plan{}, errors.New("в файле нет видео")
	}
	p := PlanVideo(in, o)
	steps := len(p.Heights)
	if in.Audio && o.HLS() {
		steps++
	}
	if p.Single > 0 {
		steps++
	}
	done := 0
	step := func(sec float64) {
		if progress != nil && in.Duration > 0 && steps > 0 {
			progress((float64(done) + min(1, sec/in.Duration)) / float64(steps))
		}
	}
	for _, h := range p.Heights {
		if err := t.Rendition(ctx, src, part, h, step); err != nil {
			return p, err
		}
		done++
	}
	if in.Audio && o.HLS() {
		if err := t.Audio(ctx, src, part, "orig", Meta{Name: "Оригинал", Default: true}, step); err != nil {
			return p, err
		}
		done++
	}
	if p.Single > 0 {
		if err := t.Single(ctx, src, part, p.Single, o.WebM, step); err != nil {
			return p, err
		}
	}
	return p, WriteMaster(part)
}

// Fill makes the qualities deferred by -lazy from the kept source, rewriting master.m3u8 after each.
func (t Tools) Fill(ctx context.Context, src, part string, heights []int, duration float64, progress func(float64)) error {
	if duration == 0 {
		if in, err := t.Probe(ctx, src); err == nil {
			duration = in.Duration
		}
	}
	for i, h := range heights {
		if err := t.Rendition(ctx, src, part, h, func(sec float64) {
			if progress != nil && duration > 0 {
				progress((float64(i) + min(1, sec/duration)) / float64(len(heights)))
			}
		}); err != nil {
			return err
		}
		if err := WriteMaster(part); err != nil {
			return err
		}
	}
	return nil
}

// Dub adds an audio track to a part that already has video.
func (t Tools) Dub(ctx context.Context, src, part, id string, m Meta, progress func(float64)) error {
	if len(Renditions(part)) == 0 {
		return errors.New("у этой части ещё нет видео: озвучка ляжет поверх готового видео")
	}
	in, err := t.Probe(ctx, src)
	if err != nil {
		return err
	}
	if !in.Audio {
		return errors.New("в файле нет звука")
	}
	if err := t.Audio(ctx, src, part, id, m, func(sec float64) {
		if progress != nil && in.Duration > 0 {
			progress(min(1, sec/in.Duration))
		}
	}); err != nil {
		return err
	}
	return WriteMaster(part)
}

// Subs adds subtitles (.vtt or .srt) as subs/<lang> with a one-segment playlist.
func Subs(src, part, lang string, m Meta) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	vtt, last, err := ToVTT(in)
	if err != nil {
		return err
	}
	err = into(filepath.Join(part, "subs", lang), func(dir string) error {
		if err := os.WriteFile(filepath.Join(dir, "subs.vtt"), vtt, 0o644); err != nil {
			return err
		}
		pl := fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:%.3f,\nsubs.vtt\n#EXT-X-ENDLIST\n",
			int(last)+1, max(last, 1))
		if err := os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte(pl), 0o644); err != nil {
			return err
		}
		return writeMeta(dir, m)
	})
	if err != nil {
		return err
	}
	return WriteMaster(part)
}

var cueTime = regexp.MustCompile(`^(\d{1,2}:)?(\d{1,2}):(\d{2})[.,](\d{3})\s*-->\s*(\d{1,2}:)?(\d{1,2}):(\d{2})[.,](\d{3})(.*)$`)

func secs(h, m, s, ms string) float64 {
	hh, _ := strconv.Atoi(strings.TrimSuffix(h, ":"))
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	x, _ := strconv.Atoi(ms)
	return float64(hh*3600+mm*60+ss) + float64(x)/1000
}

// ToVTT accepts WebVTT or SubRip and returns WebVTT and the end of the last cue.
// Markup other than <i> <b> <u> is dropped: the text goes into the page's player.
func ToVTT(r io.Reader) ([]byte, float64, error) {
	sc := bufio.NewScanner(io.LimitReader(r, 8<<20))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var b strings.Builder
	b.WriteString("WEBVTT\n")
	cues, last := 0, 0.0
	tag := regexp.MustCompile(`</?([a-zA-Z]+)[^>]*>`)
	inCue := false
	for n := 0; sc.Scan(); n++ {
		l := strings.TrimRight(strings.TrimPrefix(sc.Text(), "\ufeff"), "\r")
		if n == 0 && strings.HasPrefix(l, "WEBVTT") {
			continue
		}
		if m := cueTime.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			a, e := secs(m[1], m[2], m[3], m[4]), secs(m[5], m[6], m[7], m[8])
			if e <= a {
				return nil, 0, fmt.Errorf("строка %d: конец реплики раньше начала", n+1)
			}
			last = max(last, e)
			fmt.Fprintf(&b, "\n%s --> %s\n", stamp(a), stamp(e))
			cues++
			inCue = true
			continue
		}
		if strings.TrimSpace(l) == "" {
			inCue = false
			continue
		}
		if inCue {
			b.WriteString(tag.ReplaceAllStringFunc(l, func(t string) string {
				name := strings.ToLower(tag.FindStringSubmatch(t)[1])
				if slices.Contains([]string{"i", "b", "u"}, name) {
					if strings.HasPrefix(t, "</") {
						return "</" + name + ">"
					}
					return "<" + name + ">"
				}
				return ""
			}) + "\n")
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	if cues == 0 {
		return nil, 0, errors.New("в файле нет ни одной реплики с временем")
	}
	return []byte(b.String()), last, nil
}

func stamp(s float64) string {
	ms := int(s*1000 + 0.5)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
