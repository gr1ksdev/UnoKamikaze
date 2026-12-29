package statscard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
)

// RankingStat is one box of the card: icon, big value, small label.
// Values and labels arrive formatted/localized by the caller.
type RankingStat struct {
	Icon  string
	Value string
	Label string
}

// RankingCardData is everything drawn on the monthly statistics card.
type RankingCardData struct {
	Name     string
	Subtitle string // e.g. "🥈 2º lugar · Grupo: Amigos do Uno"
	Badge    string // e.g. "Ranking · Colocação"
	Avatar   []byte
	Stats    [7]RankingStat
}

// RankingCardToken identifies the visual content of a card, so callers can
// cache the Telegram file_id and skip rendering/upload when nothing changed.
func RankingCardToken(d RankingCardData) string {
	h := sha256.New()
	write := func(s string) { fmt.Fprintf(h, "%d:%s", len(s), s) }
	write(TemplateVersion)
	write(d.Name)
	write(d.Subtitle)
	write(d.Badge)
	for _, st := range d.Stats {
		write(st.Icon)
		write(st.Value)
		write(st.Label)
	}
	write(string(d.Avatar))
	return hex.EncodeToString(h.Sum(nil))
}

var (
	cardGreenDark  = color.RGBA{R: 4, G: 64, B: 32, A: 255}
	cardGreenLight = color.RGBA{R: 10, G: 105, B: 52, A: 255}
	cardBoxFill    = color.RGBA{R: 16, G: 42, B: 30, A: 255}
	cardBoxBorder  = color.RGBA{R: 52, G: 120, B: 80, A: 255}
	cardMuted      = color.RGBA{R: 205, G: 220, B: 210, A: 255}
	cardYellow     = color.RGBA{R: 250, G: 204, B: 21, A: 255}
)

// RenderRankingCard draws the card in the approved green-table style and
// returns JPEG bytes (1280x720).
func RenderRankingCard(d RankingCardData) ([]byte, error) {
	canvas := canvasPool.Get().(*image.RGBA)
	defer canvasPool.Put(canvas)

	// Table-green gradient, darker at the edges.
	for y := 0; y < outputHeight; y++ {
		for x := 0; x < outputWidth; x++ {
			fx := math.Abs(float64(x)/outputWidth-0.5) * 2
			fy := math.Abs(float64(y)/outputHeight-0.5) * 2
			t := 1 - math.Max(fx, fy)*0.75
			canvas.SetRGBA(x, y, blend(cardGreenDark, cardGreenLight, t))
		}
	}
	// Decorative corner cards, like the reference.
	drawCornerCard(canvas, -70, -40, 190, 270, -0.5, color.RGBA{R: 220, G: 38, B: 38, A: 255})
	drawCornerCard(canvas, outputWidth-40, 180, 150, 220, 0.45, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	drawCornerCard(canvas, outputWidth+10, 230, 150, 220, 0.45, color.RGBA{R: 250, G: 204, B: 21, A: 255})

	// Avatar with the red/yellow ring.
	circle := image.Rect(70, 60, 300, 290)
	drawRing(canvas, circle)
	inner := image.Rect(circle.Min.X+10, circle.Min.Y+10, circle.Max.X-10, circle.Max.Y-10)
	if len(d.Avatar) == 0 || drawAvatarCircle(canvas, inner, d.Avatar) != nil {
		drawInitialsAvatar(canvas, inner, d.Name)
	}

	// Name and subtitle.
	nameBox := image.Rect(345, 78, 900, 165)
	drawRichLeft(canvas, nameBox, fitRich(d.Name, 64, nameBox.Dx()), 64, textColor)
	subBox := image.Rect(345, 175, 1180, 235)
	drawRichLeft(canvas, subBox, fitRich(d.Subtitle, 34, subBox.Dx()), 34, cardMuted)

	// Mode badge, top right.
	badgeW := int(measureRich(d.Badge, 32)) + 56
	badge := image.Rect(outputWidth-50-badgeW, 55, outputWidth-50, 125)
	fillRounded(canvas, badge, 35, color.RGBA{R: 8, G: 48, B: 28, A: 255})
	strokeRounded(canvas, badge, 35, cardBoxBorder, 2)
	drawRichColor(canvas, badge, d.Badge, 32, cardYellow)

	// Divider.
	for x := 60; x < outputWidth-60; x++ {
		for y := 330; y < 333; y++ {
			canvas.SetRGBA(x, y, cardBoxBorder)
		}
	}

	// Seven stat boxes.
	const margin, gap, top, boxH = 45, 14, 365, 300
	boxW := (outputWidth - 2*margin - 6*gap) / 7
	for i, st := range d.Stats {
		x := margin + i*(boxW+gap)
		box := image.Rect(x, top, x+boxW, top+boxH)
		fillRounded(canvas, box, 26, cardBoxFill)
		strokeRounded(canvas, box, 26, cardBoxBorder, 2)
		drawRich(canvas, image.Rect(x, top+18, x+boxW, top+92), st.Icon, 54)
		drawValue(canvas, image.Rect(x+4, top+105, x+boxW-4, top+185), st.Value)
		drawLabel(canvas, image.Rect(x+6, top+195, x+boxW-6, top+boxH-12), st.Label)
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: outputQuality}); err != nil {
		return nil, fmt.Errorf("statscard: encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}

// drawValue shrinks the big number until it fits the box; points are
// never truncated.
func drawValue(canvas *image.RGBA, box image.Rectangle, value string) {
	for _, size := range []float64{52, 46, 40, 34, 28} {
		if measureRich(value, size) <= float64(box.Dx()) {
			drawRich(canvas, box, value, size)
			return
		}
	}
	drawRich(canvas, box, fitRich(value, 28, box.Dx()), 28)
}

// drawLabel wraps the label into up to two centred lines, shrinking the
// font until it fits the box (Russian labels are the long ones).
func drawLabel(canvas *image.RGBA, box image.Rectangle, label string) {
	for _, size := range []float64{27, 24, 21, 18} {
		lines := wrapLabel(label, size, box.Dx())
		if lines == nil {
			continue
		}
		lineH := int(size) + 8
		y := box.Min.Y + (box.Dy()-lineH*len(lines))/2
		for _, line := range lines {
			drawRichColor(canvas, image.Rect(box.Min.X, y, box.Max.X, y+lineH), line, size, cardMuted)
			y += lineH
		}
		return
	}
	drawRichColor(canvas, box, fitRich(label, 18, box.Dx()), 18, cardMuted)
}

func wrapLabel(label string, size float64, maxWidth int) []string {
	if measureRich(label, size) <= float64(maxWidth) {
		return []string{label}
	}
	words := strings.Fields(label)
	for i := 1; i < len(words); i++ {
		a := strings.Join(words[:i], " ")
		b := strings.Join(words[i:], " ")
		if measureRich(a, size) <= float64(maxWidth) && measureRich(b, size) <= float64(maxWidth) {
			return []string{a, b}
		}
	}
	return nil
}

func blend(a, b color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(a.R) + (float64(b.R)-float64(a.R))*t),
		G: uint8(float64(a.G) + (float64(b.G)-float64(a.G))*t),
		B: uint8(float64(a.B) + (float64(b.B)-float64(a.B))*t),
		A: 255,
	}
}

// roundedAlpha is the coverage of a rounded rectangle at a pixel centre,
// via signed distance to the shape.
func roundedAlpha(r image.Rectangle, radius, x, y int) float64 {
	cx := (float64(r.Min.X) + float64(r.Max.X)) / 2
	cy := (float64(r.Min.Y) + float64(r.Max.Y)) / 2
	hw := float64(r.Dx())/2 - float64(radius)
	hh := float64(r.Dy())/2 - float64(radius)
	dx := math.Abs(float64(x)+0.5-cx) - hw
	dy := math.Abs(float64(y)+0.5-cy) - hh
	ax, ay := math.Max(dx, 0), math.Max(dy, 0)
	dist := math.Hypot(ax, ay) + math.Min(math.Max(dx, dy), 0) - float64(radius)
	return math.Max(0, math.Min(1, 0.5-dist))
}

func fillRounded(canvas *image.RGBA, r image.Rectangle, radius int, col color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if a := roundedAlpha(r, radius, x, y); a > 0 {
				canvas.SetRGBA(x, y, blend(canvas.RGBAAt(x, y), col, a))
			}
		}
	}
}

func strokeRounded(canvas *image.RGBA, r image.Rectangle, radius int, col color.RGBA, width int) {
	inner := image.Rect(r.Min.X+width, r.Min.Y+width, r.Max.X-width, r.Max.Y-width)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			a := roundedAlpha(r, radius, x, y) - roundedAlpha(inner, max(radius-width, 0), x, y)
			if a > 0 {
				canvas.SetRGBA(x, y, blend(canvas.RGBAAt(x, y), col, math.Min(a, 1)))
			}
		}
	}
}

// drawRing paints the avatar ring: yellow on the left, red on the right,
// like the reference.
func drawRing(canvas *image.RGBA, circle image.Rectangle) {
	cx := float64(circle.Min.X+circle.Max.X) / 2
	cy := float64(circle.Min.Y+circle.Max.Y) / 2
	radius := float64(circle.Dx()) / 2
	red := color.RGBA{R: 239, G: 68, B: 68, A: 255}
	for y := circle.Min.Y; y < circle.Max.Y; y++ {
		for x := circle.Min.X; x < circle.Max.X; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			if d > radius || d < radius-11 {
				continue
			}
			t := (float64(x) - float64(circle.Min.X)) / float64(circle.Dx())
			a := math.Max(0, math.Min(1, radius-d))
			canvas.SetRGBA(x, y, blend(canvas.RGBAAt(x, y), blend(cardYellow, red, t), a))
		}
	}
}

// drawCornerCard paints one tilted decorative card with a white border.
func drawCornerCard(canvas *image.RGBA, cx, cy, w, h int, angle float64, col color.RGBA) {
	cos, sin := math.Cos(angle), math.Sin(angle)
	extent := int(math.Hypot(float64(w), float64(h))/2) + 2
	white := color.RGBA{R: 245, G: 245, B: 245, A: 255}
	for y := cy - extent; y < cy+extent; y++ {
		if y < 0 || y >= outputHeight {
			continue
		}
		for x := cx - extent; x < cx+extent; x++ {
			if x < 0 || x >= outputWidth {
				continue
			}
			dx, dy := float64(x-cx), float64(y-cy)
			lx := dx*cos + dy*sin
			ly := -dx*sin + dy*cos
			ax, ay := math.Abs(lx), math.Abs(ly)
			switch {
			case ax <= float64(w)/2-9 && ay <= float64(h)/2-9:
				canvas.SetRGBA(x, y, col)
			case ax <= float64(w)/2 && ay <= float64(h)/2:
				canvas.SetRGBA(x, y, white)
			}
		}
	}
}
