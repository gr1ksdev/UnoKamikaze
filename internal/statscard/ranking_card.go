package statscard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"

	"github.com/gr1ksdev/UnoKamikaze/assets"
)

// RankingStat is one box of the card: big value and small label. The
// icon is already printed on Gabriel's template plate; Icon is kept
// only so the token changes if the caller changes the stat set.
// Values and labels arrive formatted/localized by the caller.
type RankingStat struct {
	Icon  string
	Value string
	Label string
}

// RankingCardData is everything drawn on the monthly statistics card.
type RankingCardData struct {
	Name     string
	Subtitle string // e.g. "2º lugar · Grupo: Amigos do Uno"
	Badge    string // e.g. "Ranking · Colocação"
	// Victory selects the Vitória template plates; false is Colocação.
	Victory bool
	// BadgeInTemplate is true when Badge is exactly the Portuguese
	// badge already printed on the plate, so it is left untouched.
	// Otherwise the printed badge is covered and Badge is redrawn
	// translated, so foreign players never see Portuguese.
	BadgeInTemplate bool
	// Rank selects the plate with the medal printed on it: 1 gold,
	// 2 silver, 3 bronze. Any other value uses the no-medal plate.
	Rank   int
	Avatar []byte
	Stats  [7]RankingStat
}

// RankingCardToken identifies the visual content of a card, so callers can
// cache the Telegram file_id and skip rendering/upload when nothing changed.
// It covers mode, medal plate and template version, so a new art build
// never reuses an old cached image.
func RankingCardToken(d RankingCardData) string {
	h := sha256.New()
	write := func(s string) { fmt.Fprintf(h, "%d:%s", len(s), s) }
	write(TemplateVersion)
	write(d.Name)
	write(d.Subtitle)
	write(d.Badge)
	write(fmt.Sprint(d.Victory, d.BadgeInTemplate, d.Rank))
	for _, st := range d.Stats {
		write(st.Icon)
		write(st.Value)
		write(st.Label)
	}
	write(string(d.Avatar))
	return hex.EncodeToString(h.Sum(nil))
}

// Colours sampled from Gabriel's approved filled example.
var (
	cardPoints   = color.RGBA{R: 0xFF, G: 0xDE, B: 0x0A, A: 255}
	cardWins     = color.RGBA{R: 0xEA, G: 0xCF, B: 0x66, A: 255}
	cardSubtitle = color.RGBA{R: 0xE8, G: 0xC9, B: 0x60, A: 255}
	cardLabel    = color.RGBA{R: 0xB7, G: 0xC5, B: 0xAF, A: 255}
	cardYellow   = color.RGBA{R: 0xFF, G: 0xDE, B: 0x0A, A: 255}
	cardGreen    = color.RGBA{R: 4, G: 64, B: 32, A: 255}
)

// Geometry measured on Gabriel's PNG templates (1849x544 reference,
// normalized coordinates identical across all eight plates).
func normX(f float64) int { return int(f * outputWidth) }
func normY(f float64) int { return int(f * outputHeight) }

var (
	statCentresX = [7]float64{0.0980, 0.2392, 0.3704, 0.5010, 0.6358, 0.7716, 0.9071}
	statMaxW     = [7]float64{0.119, 0.108, 0.100, 0.108, 0.108, 0.108, 0.108}
)

// medalIndex maps a rank to its plate: 0 gold, 1 silver, 2 bronze,
// 3 no medal.
func medalIndex(rank int) int {
	if rank >= 1 && rank <= 3 {
		return rank - 1
	}
	return 3
}

// RenderRankingCard draws only the player's data over Gabriel's blank
// PNG template plate and returns JPEG bytes at 1849x544.
func RenderRankingCard(d RankingCardData) ([]byte, error) {
	canvas := canvasPool.Get().(*image.RGBA)
	defer canvasPool.Put(canvas)

	plate := plateImage(d.Victory, d.Rank)
	draw.Draw(canvas, canvas.Bounds(), plate, image.Point{}, draw.Src)

	// Photo inside the printed ring, as an ellipse matching the inner
	// circle, masked so it never covers the medal printed over the
	// ring's lower right. Without a photo the silhouette stays.
	if len(d.Avatar) > 0 {
		_ = drawAvatarEllipse(canvas, d.Avatar, d.Rank)
	}

	// Name centred in its pill.
	nameBox := image.Rect(normX(0.4066-0.145), normY(0.2508-0.07), normX(0.4066+0.145), normY(0.2508+0.07))
	nameSize := 62.0
	for nameSize > 30 && measureRich(d.Name, nameSize) > float64(nameBox.Dx()) {
		nameSize -= 3
	}
	drawRich(canvas, nameBox, fitRich(d.Name, nameSize, nameBox.Dx()), nameSize)

	// The printed subtitle pill is too short for "2º lugar · Grupo:
	// ..." in any language. Stretch its own middle horizontally to
	// x=0.635, preserving both caps, border and gradient from
	// Gabriel's art, as in the approved example; no replacement pill.
	stretchSubtitlePill(canvas, plate)
	subBox := image.Rect(normX(0.30), normY(0.4532-0.055), normX(0.622), normY(0.4532+0.055))
	subSize := 36.0
	for subSize > 22 && measureRich(d.Subtitle, subSize) > float64(subBox.Dx()) {
		subSize -= 2
	}
	drawRichColor(canvas, subBox, fitRich(d.Subtitle, subSize, subBox.Dx()), subSize, cardSubtitle)

	if !d.BadgeInTemplate {
		drawBadge(canvas, plate, d.Badge)
	}

	// Values and labels centred in each box, below the printed icons
	// (icons end at y=0.730; value centre 0.805, label centre 0.899).
	for i, st := range d.Stats {
		cx := normX(statCentresX[i])
		half := normX(statMaxW[i]) / 2
		valueCol := textColor
		switch i {
		case 0:
			valueCol = cardPoints
		case 2:
			valueCol = cardWins
		}
		drawValue(canvas, image.Rect(cx-half, normY(0.805)-38, cx+half, normY(0.805)+38), st.Value, valueCol)
		drawLabel(canvas, image.Rect(cx-half, normY(0.899)-20, cx+half, normY(0.899)+20), st.Label)
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: outputQuality}); err != nil {
		return nil, fmt.Errorf("statscard: encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}

// drawAvatarEllipse composites the photo into the ring's inner ellipse
// (centre 0.1563,0.3055; rx 0.066W, ry 0.213H), excluding the medal
// area printed over the lower right so the medal stays intact.
func drawAvatarEllipse(canvas *image.RGBA, avatar []byte, rank int) error {
	src, _, err := image.Decode(bytes.NewReader(avatar))
	if err != nil {
		return err
	}
	cx, cy := 0.1563*outputWidth, 0.3055*outputHeight
	rx, ry := 0.066*outputWidth, 0.213*outputHeight
	box := image.Rect(int(cx-rx), int(cy-ry), int(cx+rx), int(cy+ry))
	scaled := image.NewRGBA(box)
	xdraw.CatmullRom.Scale(scaled, box, src, centeredSquare(src.Bounds()), draw.Over, nil)

	// Medal printed at x 0.180-0.243, y 0.358-0.548.
	mx, my := 0.2115*outputWidth, 0.453*outputHeight
	mrx, mry := 0.038*outputWidth, 0.105*outputHeight
	mask := image.NewAlpha(box)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			dy := (float64(y) + 0.5 - cy) / ry
			d := dx*dx + dy*dy
			var a float64
			switch {
			case d <= 0.97:
				a = 1
			case d < 1.0:
				a = (1.0 - d) / 0.03
			}
			if rank >= 1 && rank <= 3 {
				mdx := (float64(x) + 0.5 - mx) / mrx
				mdy := (float64(y) + 0.5 - my) / mry
				if md := mdx*mdx + mdy*mdy; md < 1.0 {
					a *= math.Min(1, md)
				}
			}
			if a > 0 {
				mask.SetAlpha(x, y, color.Alpha{A: uint8(a * 255)})
			}
		}
	}
	draw.DrawMask(canvas, box, scaled, box.Min, mask, box.Min, draw.Over)
	return nil
}

func centeredSquare(b image.Rectangle) image.Rectangle {
	side := min(b.Dx(), b.Dy())
	x := b.Min.X + (b.Dx()-side)/2
	y := b.Min.Y + (b.Dy()-side)/2
	return image.Rect(x, y, x+side, y+side)
}

// stretchSubtitlePill widens the printed subtitle pill (x 0.287-0.489)
// to x=0.635 by stretching only its middle. Both rounded caps and the
// border remain Gabriel's pixels.
func stretchSubtitlePill(canvas *image.RGBA, plate image.Image) {
	// Include the border rows and a felt margin above/below, or the
	// stretched section loses its top and bottom border.
	y0, y1 := normY(0.378), normY(0.528)
	midSrc := image.Rect(normX(0.36), y0, normX(0.44), y1)
	midDst := image.Rect(normX(0.36), y0, normX(0.585), y1)
	xdraw.CatmullRom.Scale(canvas, midDst, plate, midSrc, draw.Src, nil)
	rightSrc := image.Rect(normX(0.44), y0, normX(0.49), y1)
	rightDst := image.Rect(normX(0.585), y0, normX(0.635), y1)
	draw.Draw(canvas, rightDst, plate, rightSrc.Min, draw.Src)
}

// drawBadge covers the Portuguese badge printed on the plate by
// filling its interior with the badge's own gradient, sampled row by
// row from clean pixels, then writes the translated text over it.
func drawBadge(canvas *image.RGBA, plate image.Image, badge string) {
	pill := image.Rect(normX(0.718), normY(0.039), normX(0.973), normY(0.221))
	inner := image.Rect(normX(0.726), normY(0.047), normX(0.965), normY(0.213))
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		left := color.RGBAModel.Convert(plate.At(normX(0.730), y)).(color.RGBA)
		right := color.RGBAModel.Convert(plate.At(normX(0.961), y)).(color.RGBA)
		for x := inner.Min.X; x < inner.Max.X; x++ {
			if roundedAlpha(inner, inner.Dy()/2, x, y) > 0.5 {
				t := float64(x-inner.Min.X) / float64(inner.Dx())
				canvas.SetRGBA(x, y, blend(left, right, t))
			}
		}
	}

	size := 46.0
	head, tail := badge, ""
	if i := strings.LastIndex(badge, "·"); i >= 0 {
		head, tail = badge[:i+len("·")], strings.TrimSpace(badge[i+len("·"):])
	}
	total := measureRich(head, size)
	if tail != "" {
		total += measureRich(" "+tail, size)
	}
	for size > 26 && total > float64(pill.Dx()-36) {
		size -= 2
		total = measureRich(head, size)
		if tail != "" {
			total += measureRich(" "+tail, size)
		}
	}
	if total > float64(pill.Dx()-36) {
		drawRichColor(canvas, pill, fitRich(badge, size, pill.Dx()-36), size, textColor)
		return
	}
	x := float64(pill.Min.X) + float64(pill.Dx())/2 - total/2
	baseline := float64(pill.Min.Y) + float64(pill.Dy()+int(size))/2
	drawRichAt(canvas, x, baseline, head, size, textColor)
	if tail != "" {
		drawRichAt(canvas, x+measureRich(head, size), baseline, " "+tail, size, cardYellow)
	}
}

// drawValue shrinks the big number until it fits the box; points are
// never truncated.
func drawValue(canvas *image.RGBA, box image.Rectangle, value string, col color.RGBA) {
	for _, size := range []float64{65, 60, 54, 48, 42, 36} {
		if measureRich(value, size) <= float64(box.Dx()) {
			drawRichColor(canvas, box, value, size, col)
			return
		}
	}
	drawRichColor(canvas, box, fitRich(value, 36, box.Dx()), 36, col)
}

// drawLabel draws the short label on one line, shrinking the font
// until it fits the box (Russian labels are the long ones).
func drawLabel(canvas *image.RGBA, box image.Rectangle, label string) {
	for _, size := range []float64{27, 25, 23, 21, 19} {
		if measureRich(label, size) <= float64(box.Dx()) {
			drawRichColor(canvas, box, label, size, cardLabel)
			return
		}
	}
	drawRichColor(canvas, box, fitRich(label, 19, box.Dx()), 19, cardLabel)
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

var (
	plateOnce sync.Once
	plates    [2][4]image.Image
)

// plateImage decodes the eight embedded template plates once and
// returns the one for the mode and rank.
func plateImage(victory bool, rank int) image.Image {
	plateOnce.Do(func() {
		for v := range assets.StatsCardPlates {
			for m, raw := range assets.StatsCardPlates[v] {
				img, _, err := image.Decode(bytes.NewReader(raw))
				if err != nil {
					// The plates are embedded and tested; a decode
					// failure means a broken build, so fall back to
					// table green.
					img = &image.Uniform{C: cardGreen}
				}
				plates[v][m] = img
			}
		}
	})
	v := 0
	if victory {
		v = 1
	}
	return plates[v][medalIndex(rank)]
}
