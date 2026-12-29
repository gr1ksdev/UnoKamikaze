// Package statscard — text rendering for the card.
//
// Keeps the x/image pipeline for Latin text (stable and fast), falls back to
// Noto Sinhala / STIX Math one glyph at a time for scripts DejaVu lacks, and
// composites colour emoji from Noto's CBDT table.
package statscard

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"sync"

	"github.com/gogpu/gg/text"
	"github.com/gogpu/gg/text/emoji"
	"github.com/gr1ksdev/UnoKamikaze/assets"
	xdraw "golang.org/x/image/draw"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

var (
	emojiMu   sync.Mutex
	emojiFace *text.FontSource
	cbdt      *emoji.CBDTExtractor
)

func sfntTable(data []byte, tag string) []byte {
	n := int(binary.BigEndian.Uint16(data[4:6]))
	for i := 0; i < n; i++ {
		o := 12 + i*16
		if o+16 > len(data) {
			break
		}
		if string(data[o:o+4]) == tag {
			off := int(binary.BigEndian.Uint32(data[o+8 : o+12]))
			l := int(binary.BigEndian.Uint32(data[o+12 : o+16]))
			if off+l <= len(data) {
				return data[off : off+l]
			}
		}
	}
	return nil
}

func isRichEmoji(r rune) bool { return r >= 0x1F000 && r <= 0x1FAFF }

// fallbackFont picks a bundled font for glyphs DejaVu lacks.
func fallbackFont(r rune) []byte {
	if r >= 0x0D80 && r <= 0x0DFF { // Sinhala
		return assets.SinhalaFont
	}
	if r >= 0x1D400 && r <= 0x1D7FF { // Mathematical alphanumerics
		return assets.MathFont
	}
	return nil
}

// richAdvance returns the horizontal advance of one rune at the given size.
func richAdvance(r rune, size float64) float64 {
	if isRichEmoji(r) {
		return size
	}
	face, err := newFace(size)
	if err == nil {
		if _, advance, ok := face.GlyphBounds(r); ok {
			defer face.Close()
			return float64(advance.Round())
		}
		face.Close()
	}
	data := fallbackFont(r)
	if data == nil {
		return size * 0.75
	}
	src, err := text.NewFontSource(data)
	if err != nil {
		return size * 0.75
	}
	return src.Face(size).Advance(string(r))
}

// measureRich measures a whole string, treating each complete emoji sequence
// (flags, ZWJ families, skin tones) as one glyph.
func measureRich(s string, size float64) float64 {
	total := 0.0
	for _, run := range emoji.Segment(s) {
		if run.IsEmoji {
			total += size
			continue
		}
		for _, r := range run.Text {
			total += richAdvance(r, size)
		}
	}
	return total
}

func fitRich(s string, size float64, maxWidth int) string {
	if measureRich(s, size) <= float64(maxWidth) {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		candidate := string(runes) + "…"
		if measureRich(candidate, size) <= float64(maxWidth) {
			return candidate
		}
	}
	return ""
}

// drawFallbackGlyph draws one glyph with gg using a fresh FontSource, avoiding
// gg's cross-font glyph-cache interference.
func drawFallbackGlyph(canvas *image.RGBA, r rune, x, baseline, size float64, col color.RGBA) {
	data := fallbackFont(r)
	if data == nil {
		return
	}
	src, err := text.NewFontSource(data)
	if err != nil {
		return
	}
	text.Draw(canvas, string(r), src.Face(size), x, baseline, col)
}

// drawRichEmoji composites the CBDT bitmap for one complete emoji sequence.
// Shaping the whole sequence gives the single ligature glyph for flags, ZWJ
// families and skin-tone variants instead of drawing their components apart.
func drawRichEmoji(canvas *image.RGBA, sequence string, x, baseline, size float64) {
	emojiMu.Lock()
	defer emojiMu.Unlock()
	if cbdt == nil {
		emojiFace, _ = text.NewFontSource(assets.ColorEmojiFont)
		if emojiFace == nil {
			return
		}
		cbdt, _ = emoji.NewCBDTExtractor(
			sfntTable(assets.ColorEmojiFont, "CBDT"),
			sfntTable(assets.ColorEmojiFont, "CBLC"),
		)
	}
	if cbdt == nil {
		return
	}
	shaped := text.Shape(sequence, emojiFace.Face(size))
	if len(shaped) == 0 {
		return
	}
	gid := uint16(shaped[0].GID)
	bitmap, err := cbdt.GetGlyph(gid, uint16(size))
	if err != nil {
		return
	}
	img, err := bitmap.Decode()
	if err != nil {
		return
	}
	scale := float64(size) / float64(max(bitmap.PPEM, 1))
	w := max(1, int(float64(img.Bounds().Dx())*scale))
	h := max(1, int(float64(img.Bounds().Dy())*scale))
	target := image.Rect(int(x), int(baseline)-h+int(size/5), int(x)+w, int(baseline)-h+int(size/5)+h)
	scaled := image.NewRGBA(target)
	xdraw.CatmullRom.Scale(scaled, target, img, img.Bounds(), draw.Over, nil)
	draw.Draw(canvas, target, scaled, target.Min, draw.Over)
}

var textColor = color.RGBA{R: 255, G: 255, B: 255, A: 255}

// drawRich draws s centred in box.
func drawRich(canvas *image.RGBA, box image.Rectangle, s string, size float64) {
	drawRichColor(canvas, box, s, size, textColor)
}

// drawRichColor draws s centred in box in the given colour.
func drawRichColor(canvas *image.RGBA, box image.Rectangle, s string, size float64, col color.RGBA) {
	total := measureRich(s, size)
	x := float64(box.Min.X) + float64(box.Dx())/2 - total/2
	baseline := float64(box.Min.Y) + float64(box.Dy()+int(size))/2
	drawRichAt(canvas, x, baseline, s, size, col)
}

// drawRichLeft draws s left-aligned at x, vertically centred in box.
func drawRichLeft(canvas *image.RGBA, box image.Rectangle, s string, size float64, col color.RGBA) {
	baseline := float64(box.Min.Y) + float64(box.Dy()+int(size))/2
	drawRichAt(canvas, float64(box.Min.X), baseline, s, size, col)
}

func drawRichAt(canvas *image.RGBA, x, baseline float64, s string, size float64, col color.RGBA) {

	base, err := newFace(size)
	if err != nil {
		return
	}
	defer base.Close()
	dr := &xfont.Drawer{Dst: canvas, Src: image.NewUniform(col), Face: base}
	for _, run := range emoji.Segment(s) {
		if run.IsEmoji {
			drawRichEmoji(canvas, run.Text, x, baseline, size)
			x += size
			continue
		}
		for _, r := range run.Text {
			_, advance, ok := base.GlyphBounds(r)
			if ok {
				dr.Dot = fixed.P(int(x), int(baseline))
				dr.DrawString(string(r))
				x += float64(advance.Round())
				continue
			}
			drawFallbackGlyph(canvas, r, x, baseline, size, col)
			x += richAdvance(r, size)
		}
	}
}

// drawInitialsAvatar draws initials in the circle using the fallback chain.
func drawInitialsAvatar(canvas *image.RGBA, circle image.Rectangle, name string) {
	filled := image.NewRGBA(circle)
	draw.Draw(filled, circle, &image.Uniform{C: color.RGBA{R: 38, G: 42, B: 46, A: 255}}, image.Point{}, draw.Src)
	draw.DrawMask(canvas, circle, filled, circle.Min, circleMask(circle), circle.Min, draw.Over)
	size := float64(min(circle.Dx(), circle.Dy())) * 0.42
	drawRichColor(canvas, circle, nameInitials(name), size, color.RGBA{R: 190, G: 198, B: 204, A: 255})
}
