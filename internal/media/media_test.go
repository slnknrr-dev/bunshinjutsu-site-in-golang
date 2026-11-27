package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestLadder: steps within the bounds and not above the source; a tiny source keeps its height (VIDEO_RND §3).
func TestLadder(t *testing.T) {
	for _, c := range []struct {
		min, max, h int
		want        []int
	}{
		{0, 0, 1080, []int{144, 240, 360, 480, 720, 1080}},
		{144, 480, 1080, []int{144, 240, 360, 480}},
		{360, 1080, 720, []int{360, 480, 720}},
		{0, 0, 360, []int{144, 240, 360}},
		{480, 1080, 360, []int{360}},
		{0, 0, 101, []int{100}},
	} {
		if got := Ladder(c.min, c.max, c.h); !slices.Equal(got, c.want) {
			t.Fatalf("Ladder(%d,%d,%d) = %v, want %v", c.min, c.max, c.h, got, c.want)
		}
	}
}

// TestPlan: -lazy makes the lowest now, -j alone has no HLS, -j -k both.
func TestPlan(t *testing.T) {
	in := Info{Height: 720, Video: true}
	if p := PlanVideo(in, Options{}); len(p.Heights) != 5 || p.Single != 0 || len(p.Deferred) != 0 {
		t.Fatalf("default: %+v", p)
	}
	if p := PlanVideo(in, Options{Lazy: true}); !slices.Equal(p.Heights, []int{144}) || len(p.Deferred) != 4 {
		t.Fatalf("lazy: %+v", p)
	}
	if p := PlanVideo(in, Options{Juice: true}); len(p.Heights) != 0 || p.Single != 720 {
		t.Fatalf("-j: %+v", p)
	}
	if p := PlanVideo(in, Options{Juice: true, Keep: true, Max: 480}); len(p.Heights) != 4 || p.Single != 480 {
		t.Fatalf("-j -k: %+v", p)
	}
}

// TestToVTT: SubRip becomes WebVTT, foreign markup is dropped, a broken cue is an error.
func TestToVTT(t *testing.T) {
	srt := "\ufeff1\r\n00:00:01,500 --> 00:00:03,000\r\nПривет, <i>мир</i> <font color=red>!</font>\r\n\r\n2\r\n01:02:03,004 --> 01:02:05,000\r\n<script>x</script>Вторая\r\n"
	vtt, last, err := ToVTT(strings.NewReader(srt))
	if err != nil {
		t.Fatal(err)
	}
	want := "WEBVTT\n\n00:00:01.500 --> 00:00:03.000\nПривет, <i>мир</i> !\n\n01:02:03.004 --> 01:02:05.000\nxВторая\n"
	if string(vtt) != want || last != 3725 {
		t.Fatalf("got %q last %v", vtt, last)
	}
	if v, _, err := ToVTT(strings.NewReader("WEBVTT\n\n00:01.000 --> 00:02.000 align:start\nТекст\n")); err != nil || !strings.Contains(string(v), "00:00:01.000 --> 00:00:02.000\nТекст") {
		t.Fatalf("vtt in: %q %v", v, err)
	}
	for _, bad := range []string{"просто текст", "1\n00:00:05,000 --> 00:00:01,000\nназад\n"} {
		if _, _, err := ToVTT(strings.NewReader(bad)); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

// tools finds ffmpeg for the end-to-end test: BUNSHIN_FFMPEG or PATH.
func tools(t *testing.T) Tools {
	t.Helper()
	tl, err := Locate(os.Getenv("BUNSHIN_FFMPEG"))
	if err != nil {
		t.Skip("no ffmpeg: set BUNSHIN_FFMPEG to run the transcoder test")
	}
	return tl
}

// source writes a 640×360, 8 s test pattern with a tone.
func source(t *testing.T, tl Tools, dir string) string {
	t.Helper()
	src := filepath.Join(dir, "src.mp4")
	out, err := exec.Command(tl.FFmpeg, "-hide_banner", "-loglevel", "error", "-y", "-filter_complex",
		"testsrc=size=640x360:rate=25:duration=8[v];sine=frequency=440:sample_rate=48000:duration=8[a]",
		"-map", "[v]", "-map", "[a]", "-c:v", tl.H264, "-b:v", "600k", "-c:a", "aac", src).CombinedOutput()
	if err != nil {
		t.Fatalf("source: %v %s", err, out)
	}
	return src
}

// TestTranscode: a video becomes three qualities with aligned segments, its sound and a master;
// a dub and subtitles join the master; -lazy defers, Fill completes; -j -k adds video.mp4.
func TestTranscode(t *testing.T) {
	tl := tools(t)
	dir := t.TempDir()
	src := source(t, tl, dir)
	ctx := context.Background()
	part := filepath.Join(dir, "media", "slug", "s1e1")
	var last float64
	p, err := tl.Video(ctx, src, part, Options{Max: 1080}, func(f float64) { last = f })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Heights, []int{144, 240, 360}) || last < 0.5 || last > 1 {
		t.Fatalf("plan %+v progress %v", p, last)
	}
	rs := Renditions(part)
	if len(rs) != 3 || rs[2].Width != 640 || rs[2].Height != 360 || !strings.HasPrefix(rs[2].Codec, "avc1.") || rs[0].Bandwidth <= 0 || rs[0].Bandwidth >= rs[2].Bandwidth {
		t.Fatalf("renditions %+v", rs)
	}
	for _, r := range rs {
		_, segs, _ := ReadPlaylist(filepath.Join(part, "video", strconv.Itoa(r.Height)+"p", "index.m3u8"))
		if len(segs) != 2 || segs[0].Duration < 5.9 || segs[0].Duration > 6.1 {
			t.Fatalf("%dp segments %+v", r.Height, segs)
		}
	}
	if err := tl.Dub(ctx, src, part, "dub-7", Meta{Name: "Студия \"Эхо\"", Lang: "ru"}, nil); err != nil {
		t.Fatal(err)
	}
	srt := filepath.Join(dir, "ru.srt")
	os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:02,000\nРеплика\n"), 0o644)
	if err := Subs(srt, part, "ru", Meta{Name: "Русские", Lang: "ru", Default: true}); err != nil {
		t.Fatal(err)
	}
	m, _ := os.ReadFile(filepath.Join(part, "master.m3u8"))
	master := string(m)
	for _, want := range []string{`NAME="Оригинал",LANGUAGE="und",DEFAULT=YES`, `NAME="Студия 'Эхо'",LANGUAGE="ru",DEFAULT=NO,AUTOSELECT=YES,URI="audio/dub-7/index.m3u8"`,
		`TYPE=SUBTITLES,GROUP-ID="subs",NAME="Русские"`, "RESOLUTION=640x360,CODECS=\"" + rs[2].Codec + ",mp4a.40.2\",AUDIO=\"aud\",SUBTITLES=\"subs\"\nvideo/360p/index.m3u8"} {
		if !strings.Contains(master, want) {
			t.Fatalf("master lacks %q:\n%s", want, master)
		}
	}
	if strings.Index(master, "video/144p") > strings.Index(master, "video/360p") {
		t.Fatal("qualities not lowest first")
	}
	if err := tl.Dub(ctx, src, filepath.Join(dir, "media", "slug", "s1e2"), "dub-1", Meta{Name: "x"}, nil); err == nil {
		t.Fatal("a dub without video accepted")
	}

	lazy := filepath.Join(dir, "media", "slug", "s1e3")
	p, err = tl.Video(ctx, src, lazy, Options{Lazy: true, Juice: true, Keep: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(Renditions(lazy)) != 1 || !slices.Equal(p.Deferred, []int{240, 360}) || !fileExists(filepath.Join(lazy, "video.mp4")) {
		t.Fatalf("lazy: %+v", p)
	}
	if err := tl.Fill(ctx, src, lazy, p.Deferred, p.Info.Duration, nil); err != nil {
		t.Fatal(err)
	}
	if m, _ := os.ReadFile(filepath.Join(lazy, "master.m3u8")); strings.Count(string(m), "EXT-X-STREAM-INF") != 3 {
		t.Fatalf("after fill:\n%s", m)
	}
	if tl.WebMVideo == "" {
		if _, err := tl.Video(ctx, src, filepath.Join(dir, "media", "slug", "s1e4"), Options{Juice: true, WebM: true}, nil); err == nil || !strings.Contains(err.Error(), "VP9") {
			t.Fatalf("-webm without an encoder: %v", err)
		}
	}
	if _, err := tl.Video(ctx, srt, filepath.Join(dir, "media", "slug", "s1e5"), Options{}, nil); err == nil {
		t.Fatal("subtitles accepted as a video")
	}
}
