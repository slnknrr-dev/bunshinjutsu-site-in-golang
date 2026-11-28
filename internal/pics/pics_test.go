package pics

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func pngOf(img image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// TestProcess: proportions kept, never enlarged, transparency on white; bad input refused.
func TestProcess(t *testing.T) {
	for _, c := range []struct {
		w, h   int
		box    Box
		ww, wh int
	}{
		{2000, 1000, Still, 1280, 640},
		{1000, 3000, Poster, 300, 900},
		{400, 300, Still, 400, 300}, // smaller than the box: as is
		{3000, 3000, Photo, 600, 600},
	} {
		out, err := Process(pngOf(image.NewRGBA(image.Rect(0, 0, c.w, c.h))), c.box)
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || format != "jpeg" || cfg.Width != c.ww || cfg.Height != c.wh {
			t.Fatalf("%dx%d → %s %dx%d, want %dx%d", c.w, c.h, format, cfg.Width, cfg.Height, c.ww, c.wh)
		}
	}

	// a transparent image becomes white; a black-and-white checker averages to grey
	img := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 100 {
			if (x+y)%2 == 0 {
				img.Set(100+x, y, color.Black)
			} else {
				img.Set(100+x, y, color.White)
			}
		}
	}
	small := Shrink(img, Box{20, 20})
	if c := small.RGBAAt(2, 2); c.R != 255 || c.G != 255 {
		t.Fatalf("transparent → %v, want white", c)
	}
	if c := small.RGBAAt(15, 10); c.R < 120 || c.R > 135 {
		t.Fatalf("checker → %v, want grey", c)
	}

	var jb bytes.Buffer
	jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 50, 50)), nil)
	for name, raw := range map[string][]byte{
		"html":   []byte("<html><script>alert(1)</script></html>"),
		"tiny":   jb.Bytes(),
		"broken": pngOf(image.NewRGBA(image.Rect(0, 0, 300, 300)))[:200],
		"huge":   make([]byte, MaxBytes+1),
	} {
		if _, err := Process(raw, Still); !errors.Is(err, ErrBad) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	a, err := Save(dir, []byte("one"))
	if err != nil || !Name.MatchString(a) {
		t.Fatal(a, err)
	}
	if b, _ := Save(dir, []byte("one")); b != a {
		t.Fatal("the same content has the same name")
	}
	if b, _ := Save(dir, []byte("two")); b == a {
		t.Fatal("other content, other name")
	}
}
