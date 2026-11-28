// Package pics checks, shrinks and re-encodes posters, stills and photos (PICTURES_RND §4).
package pics

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // decoders
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
)

const (
	MaxBytes = 8 << 20
	MinSide  = 100
	maxPix   = 50_000_000 // a decoded image above this is refused before decoding
)

// Box is the frame a picture is shrunk into.
type Box struct{ W, H int }

var (
	Poster = Box{600, 900}
	Photo  = Box{600, 600}
	Still  = Box{1280, 720}
)

var ErrBad = errors.New("картинка")

// Name is what a stored file is called: 12 hex digits of sha256 and .jpg.
var Name = regexp.MustCompile(`^[0-9a-f]{12}\.jpg$`)

// Process decodes PNG, JPEG or GIF, shrinks it into the box and returns JPEG bytes without metadata.
func Process(raw []byte, box Box) ([]byte, error) {
	if len(raw) > MaxBytes {
		return nil, fmt.Errorf("%w: больше %d МБ", ErrBad, MaxBytes>>20)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: нужен PNG, JPEG или GIF", ErrBad)
	}
	if min(cfg.Width, cfg.Height) < MinSide || cfg.Width*cfg.Height > maxPix {
		return nil, fmt.Errorf("%w: меньшая сторона — от %d px, всего не больше 50 Мп", ErrBad, MinSide)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: файл повреждён", ErrBad)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, Shrink(img, box), &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Shrink fits img into the box keeping proportions, averaging the source pixels that
// fall into each target pixel; it never enlarges. Transparency is laid on white.
func Shrink(img image.Image, box Box) *image.RGBA {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	w, h := sw, sh
	if w > box.W {
		w, h = box.W, max(1, sh*box.W/sw)
	}
	if h > box.H {
		w, h = max(1, sw*box.H/sh), box.H
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*sh/h, b.Min.Y+max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := b.Min.X+x*sw/w, b.Min.X+max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBA64Model.Convert(img.At(sx, sy)).(color.NRGBA64)
					a := uint64(c.A)
					// over white: c*a + 0xffff*(1-a)
					r += (uint64(c.R)*a + 0xffff*(0xffff-a)) / 0xffff
					g += (uint64(c.G)*a + 0xffff*(0xffff-a)) / 0xffff
					bl += (uint64(c.B)*a + 0xffff*(0xffff-a)) / 0xffff
					n++
				}
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 0xff})
		}
	}
	return dst
}

// Save writes data under dir by its hash and returns the file name; an existing file is kept.
func Save(dir string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:6]) + ".jpg"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); err == nil {
		return name, nil
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	return name, os.Rename(tmp, p)
}
