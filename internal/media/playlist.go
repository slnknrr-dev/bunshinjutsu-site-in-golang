// playlist.go: codec strings from init segments, media playlists and master.m3u8 (VIDEO_RND §3).
package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Meta describes an audio or subtitle track; kept as meta.json next to its playlist.
type Meta struct {
	Name    string `json:"name"`
	Lang    string `json:"lang,omitempty"`
	Forced  bool   `json:"forced,omitempty"`
	Default bool   `json:"default,omitempty"`
}

func writeMeta(dir string, m Meta) error {
	b, _ := json.Marshal(m)
	return os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o644)
}

func readMeta(dir string) Meta {
	var m Meta
	if b, err := os.ReadFile(filepath.Join(dir, "meta.json")); err == nil {
		json.Unmarshal(b, &m)
	}
	if m.Name == "" {
		m.Name = filepath.Base(dir)
	}
	return m
}

// box finds the first box of type typ at any depth (init segments are small) and returns its payload.
func box(b []byte, typ string) []byte {
	for i := 4; i+4 <= len(b); i++ {
		if string(b[i:i+4]) != typ {
			continue
		}
		size := int(binary.BigEndian.Uint32(b[i-4:]))
		if size >= 8 && i-4+size <= len(b) {
			return b[i+4 : i-4+size]
		}
	}
	return nil
}

// VideoInit reads "avc1.PPCCLL" and the frame size from an init segment.
func VideoInit(path string) (codec string, w, h int, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", 0, 0, err
	}
	avc1 := box(b, "avc1")
	if len(avc1) < 28 {
		return "", 0, 0, fmt.Errorf("%s: no avc1", path)
	}
	// VisualSampleEntry: 6 reserved, 2 index, 16 predefined, then width and height
	w, h = int(binary.BigEndian.Uint16(avc1[24:])), int(binary.BigEndian.Uint16(avc1[26:]))
	c := box(avc1, "avcC")
	if len(c) < 4 {
		return "", 0, 0, fmt.Errorf("%s: no avcC", path)
	}
	return fmt.Sprintf("avc1.%02x%02x%02x", c[1], c[2], c[3]), w, h, nil
}

// Segment is one entry of a media playlist.
type Segment struct {
	URI      string
	Duration float64
}

// ReadPlaylist parses a VOD media playlist: the init segment and the segments.
func ReadPlaylist(path string) (init string, segs []Segment, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	var dur float64
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(l, "#EXT-X-MAP:"):
			if _, v, ok := strings.Cut(l, `URI="`); ok {
				init, _, _ = strings.Cut(v, `"`)
			}
		case strings.HasPrefix(l, "#EXTINF:"):
			v, _, _ := strings.Cut(strings.TrimPrefix(l, "#EXTINF:"), ",")
			dur, _ = strconv.ParseFloat(v, 64)
		case l != "" && !strings.HasPrefix(l, "#"):
			segs = append(segs, Segment{URI: l, Duration: dur})
		}
	}
	return init, segs, nil
}

// peak is the highest bit rate over the segments of a playlist, in bits per second.
func peak(dir string) int {
	_, segs, err := ReadPlaylist(filepath.Join(dir, "index.m3u8"))
	if err != nil {
		return 0
	}
	best := 0
	for _, s := range segs {
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(s.URI)))
		if err != nil || s.Duration <= 0 {
			continue
		}
		best = max(best, int(float64(st.Size())*8/s.Duration))
	}
	return best
}

// Rendition is a finished video quality.
type Rendition struct {
	Height, Width, Bandwidth int
	Codec                    string
}

// Renditions lists the finished video qualities of a part, lowest first.
func Renditions(part string) []Rendition {
	ents, _ := os.ReadDir(filepath.Join(part, "video"))
	var out []Rendition
	for _, e := range ents {
		h, err := strconv.Atoi(strings.TrimSuffix(e.Name(), "p"))
		dir := filepath.Join(part, "video", e.Name())
		if err != nil || !e.IsDir() || !fileExists(filepath.Join(dir, "index.m3u8")) {
			continue
		}
		codec, w, _, err := VideoInit(filepath.Join(dir, "init.mp4"))
		if err != nil {
			continue
		}
		out = append(out, Rendition{Height: h, Width: w, Codec: codec, Bandwidth: peak(dir)})
	}
	slices.SortFunc(out, func(a, b Rendition) int { return a.Height - b.Height })
	return out
}

func tracks(part, kind string) []string {
	ents, _ := os.ReadDir(filepath.Join(part, kind))
	var out []string
	for _, e := range ents {
		if e.IsDir() && fileExists(filepath.Join(part, kind, e.Name(), "index.m3u8")) {
			out = append(out, e.Name())
		}
	}
	// the original sound first, then dubs by id
	slices.SortStableFunc(out, func(a, b string) int {
		if (a == "orig") != (b == "orig") {
			if a == "orig" {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return out
}

func quote(s string) string { return strings.NewReplacer(`"`, "'", "\n", " ", "\r", " ").Replace(s) }

// WriteMaster rebuilds <part>/master.m3u8 from the finished tracks; without video it removes it.
func WriteMaster(part string) error {
	vids := Renditions(part)
	target := filepath.Join(part, "master.m3u8")
	if len(vids) == 0 {
		os.Remove(target)
		return nil
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n\n")
	auds, subs := tracks(part, "audio"), tracks(part, "subs")
	audioBW := 0
	for i, id := range auds {
		m := readMeta(filepath.Join(part, "audio", id))
		audioBW = max(audioBW, peak(filepath.Join(part, "audio", id)))
		fmt.Fprintf(&b, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"%s\",LANGUAGE=\"%s\",DEFAULT=%s,AUTOSELECT=YES,URI=\"audio/%s/index.m3u8\"\n",
			quote(m.Name), quote(orStr(m.Lang, "und")), yes(i == 0), id)
	}
	for _, id := range subs {
		m := readMeta(filepath.Join(part, "subs", id))
		fmt.Fprintf(&b, "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"%s\",LANGUAGE=\"%s\",DEFAULT=NO,AUTOSELECT=%s,FORCED=%s,URI=\"subs/%s/index.m3u8\"\n",
			quote(m.Name), quote(orStr(m.Lang, "und")), yes(m.Default), yes(m.Forced), id)
	}
	b.WriteString("\n")
	for _, v := range vids {
		codecs, extra := v.Codec, ""
		if len(auds) > 0 {
			codecs += ",mp4a.40.2"
			extra += `,AUDIO="aud"`
		}
		if len(subs) > 0 {
			extra += `,SUBTITLES="subs"`
		}
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d,CODECS=\"%s\"%s\nvideo/%dp/index.m3u8\n", v.Bandwidth+audioBW, v.Width, v.Height, codecs, extra, v.Height)
	}
	return writeAtomic(target, []byte(b.String()))
}

func yes(v bool) string {
	if v {
		return "YES"
	}
	return "NO"
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// writeAtomic replaces a file through a temporary one: a reader sees the old or the new.
func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
