// Package statscard draws the monthly statistics card folded under
// /ranking, in the green-table style Gabriel approved on 2026-12-29.
// It has no Telegram or SQL dependency: callers supply localized labels,
// formatted values and an optional avatar image and receive JPEG bytes.
// The background plate is the blank template card Gabriel supplied
// (one per ranking mode); text, numbers and photo are drawn in code at
// his coordinates with the player's real data, so labels follow the
// user's language.
package statscard

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // avatar decoder
	_ "image/png"  // avatar decoder
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/gr1ksdev/UnoKamikaze/assets"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

// Card size follows Gabriel's template reference (1648x472 per card),
// scaled to 1280 wide; shown small in chat, a smaller JPEG keeps the
// Telegram upload in the few-hundred-ms range.
const (
	outputWidth   = 1280
	outputHeight  = 367
	outputQuality = 85

	// TemplateVersion changes whenever the drawing code or output size
	// changes, so cached file_ids from an older build are not reused.
	TemplateVersion = "ranking-card-v3-template"
)

var (
	fontOnce sync.Once
	baseFont *opentype.Font
	fontErr  error

	canvasPool = sync.Pool{New: func() any {
		return image.NewRGBA(image.Rect(0, 0, outputWidth, outputHeight))
	}}
)

func loadFont() (*opentype.Font, error) {
	fontOnce.Do(func() {
		baseFont, fontErr = opentype.Parse(assets.StatsFont)
		if fontErr != nil {
			fontErr = fmt.Errorf("statscard: parse font: %w", fontErr)
		}
	})
	return baseFont, fontErr
}

func newFace(size float64) (font.Face, error) {
	f, err := loadFont()
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, fmt.Errorf("statscard: font face: %w", err)
	}
	return face, nil
}

// drawAvatarCircle composites a profile photo into the circular slot.
func drawAvatarCircle(canvas *image.RGBA, circle image.Rectangle, avatar []byte) error {
	src, _, err := image.Decode(bytes.NewReader(avatar))
	if err != nil {
		return err
	}
	scaled := image.NewRGBA(circle)
	xdraw.CatmullRom.Scale(scaled, circle, src, centeredSquare(src.Bounds()), draw.Over, nil)
	draw.DrawMask(canvas, circle, scaled, circle.Min, circleMask(circle), circle.Min, draw.Over)
	return nil
}

func centeredSquare(b image.Rectangle) image.Rectangle {
	side := min(b.Dx(), b.Dy())
	x := b.Min.X + (b.Dx()-side)/2
	y := b.Min.Y + (b.Dy()-side)/2
	return image.Rect(x, y, x+side, y+side)
}

func circleMask(r image.Rectangle) *image.Alpha {
	mask := image.NewAlpha(r)
	side := float64(min(r.Dx(), r.Dy()))
	cx, cy := float64(r.Min.X)+side/2, float64(r.Min.Y)+side/2
	radius := side/2 - 1
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			var a uint8
			switch {
			case d <= radius-1:
				a = 255
			case d < radius+1:
				a = uint8((radius + 1 - d) * 255 / 2)
			}
			mask.SetAlpha(x, y, color.Alpha{A: a})
		}
	}
	return mask
}

func nameInitials(name string) string {
	var b []rune
	for _, word := range strings.Fields(name) {
		if len(b) == 2 {
			break
		}
		r, _ := utf8.DecodeRuneInString(word)
		if r != utf8.RuneError && unicode.IsLetter(r) {
			b = append(b, unicode.ToUpper(r))
		}
	}
	if len(b) == 0 {
		return "?"
	}
	return string(b)
}
