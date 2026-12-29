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
	Subtitle string // e.g. "🥈 2º lugar · Grupo: Amigos do Uno"
	Badge    string // e.g. "Ranking · Colocação"
	// Victory selects the Vitória template plate; false is Colocação.
	Victory bool
	// BadgeInTemplate is true when Badge is exactly the Portuguese
	// badge already printed on the plate, so it is left untouched.
	// Otherwise the printed badge is covered and Badge is redrawn
	// translated, so foreign players never see Portuguese.
	BadgeInTemplate bool
	Avatar          []byte
	Stats           [7]RankingStat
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
	write(fmt.Sprint(d.Victory, d.BadgeInTemplate))
	for _, st := range d.Stats {
		write(st.Icon)
		write(st.Value)
		write(st.Label)
	}
	write(string(d.Avatar))
	return hex.EncodeToString(h.Sum(nil))
}

var (
	cardGreenDark = color.RGBA{R: 4, G: 64, B: 32, A: 255}
	cardBoxBorder = color.RGBA{R: 92, G: 190, B: 110, A: 255}
	cardBadgeFill = color.RGBA{R: 5, G: 52, B: 26, A: 255}
	cardMuted     = color.RGBA{R: 220, G: 232, B: 222, A: 255}
	cardYellow    = color.RGBA{R: 250, G: 204, B: 21, A: 255}
)

// Template geometry: Gabriel's reference is 1648x472 per card, with
// coordinates at the centre of each fill area. Everything drawn here
// scales proportionally from that reference.
const (
	refWidth  = 1648.0
	refHeight = 472.0
)

func refX(x float64) int { return int(x * outputWidth / refWidth) }
func refY(y float64) int { return int(y * outputHeight / refHeight) }

// statCentresX are the box centres from Gabriel's coordinate table.
var statCentresX = [7]float64{162, 394, 610, 828, 1052, 1274, 1496}

// RenderRankingCard draws the player's data over Gabriel's blank
// template plate and returns JPEG bytes (1280x367).
func RenderRankingCard(d RankingCardData) ([]byte, error) {
	canvas := canvasPool.Get().(*image.RGBA)
	defer canvasPool.Put(canvas)

	draw.Draw(canvas, canvas.Bounds(), plateImage(d.Victory), image.Point{}, draw.Src)

	// Photo in the template ring (centre 253,145). Without a photo
	// the template's silhouette stays; initials would cover his art.
	photoR := refX(101)
	photo := image.Rect(refX(253)-photoR, refY(145)-photoR, refX(253)+photoR, refY(145)+photoR)
	if len(d.Avatar) > 0 {
		_ = drawAvatarCircle(canvas, photo, d.Avatar)
	}

	// Name pill (centre 670,119) and position/group pill (637,208).
	nameBox := image.Rect(refX(415), refY(82), refX(1025), refY(156))
	drawRichLeft(canvas, nameBox, fitRich(d.Name, 46, nameBox.Dx()), 46, textColor)
	// The template subtitle pill is too short for "2º lugar · Grupo:
	// ..." in any language, so it is widened in the same style.
	subPill := image.Rect(refX(462), refY(175), refX(1182), refY(241))
	fillRounded(canvas, subPill, subPill.Dy()/2, cardBadgeFill)
	strokeRounded(canvas, subPill, subPill.Dy()/2, cardBoxBorder, 2)
	subBox := image.Rect(refX(500), refY(178), refX(1150), refY(238))
	subSize := 27.0
	for subSize > 19 && measureRich(d.Subtitle, subSize) > float64(subBox.Dx()) {
		subSize -= 2
	}
	drawRichLeft(canvas, subBox, fitRich(d.Subtitle, subSize, subBox.Dx()), subSize, cardMuted)

	if !d.BadgeInTemplate {
		drawBadge(canvas, d.Badge)
	}

	// Values at Gabriel's centres (Y=390), labels below inside the
	// boxes, with bottom margin so they never clip.
	for i, st := range d.Stats {
		cx := refX(statCentresX[i])
		half := refX(100)
		drawValue(canvas, image.Rect(cx-half, refY(338), cx+half, refY(394)), st.Value)
		drawLabel(canvas, image.Rect(cx-half, refY(390), cx+half, refY(442)), st.Label)
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: outputQuality}); err != nil {
		return nil, fmt.Errorf("statscard: encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}

// drawBadge covers the Portuguese badge printed on the plate and
// redraws it translated, same pill shape: white "Ranking ·" and the
// mode name in yellow, like the template.
func drawBadge(canvas *image.RGBA, badge string) {
	pill := image.Rect(refX(1206), refY(33), refX(1600), refY(107))
	fillRounded(canvas, pill, pill.Dy()/2, cardBadgeFill)
	strokeRounded(canvas, pill, pill.Dy()/2, cardBoxBorder, 2)

	const size = 30.0
	head, tail := badge, ""
	if i := strings.LastIndex(badge, "·"); i >= 0 {
		head, tail = badge[:i+len("·")], strings.TrimSpace(badge[i+len("·"):])
	}
	total := measureRich(head, size)
	if tail != "" {
		total += measureRich(" "+tail, size)
	}
	if total > float64(pill.Dx()-24) {
		drawRichColor(canvas, pill, fitRich(badge, size, pill.Dx()-24), size, textColor)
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
func drawValue(canvas *image.RGBA, box image.Rectangle, value string) {
	for _, size := range []float64{38, 34, 30, 26, 22} {
		if measureRich(value, size) <= float64(box.Dx()) {
			drawRich(canvas, box, value, size)
			return
		}
	}
	drawRich(canvas, box, fitRich(value, 22, box.Dx()), 22)
}

// drawLabel wraps the label into up to two centred lines, shrinking the
// font until it fits the box (Russian labels are the long ones).
func drawLabel(canvas *image.RGBA, box image.Rectangle, label string) {
	for _, size := range []float64{17, 15, 13} {
		lines := wrapLabel(label, size, box.Dx())
		if lines == nil {
			continue
		}
		lineH := int(size) + 2
		y := box.Min.Y + (box.Dy()-lineH*len(lines))/2
		for _, line := range lines {
			drawRichColor(canvas, image.Rect(box.Min.X, y, box.Max.X, y+lineH), line, size, cardMuted)
			y += lineH
		}
		return
	}
	drawRichColor(canvas, box, fitRich(label, 13, box.Dx()), 13, cardMuted)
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

var (
	plateOnce      sync.Once
	placementPlate image.Image
	victoryPlate   image.Image
)

// plateImage decodes the embedded template plates once.
func plateImage(victory bool) image.Image {
	plateOnce.Do(func() {
		decode := func(raw []byte) image.Image {
			img, _, err := image.Decode(bytes.NewReader(raw))
			if err != nil {
				// The plates are embedded and tested; a decode failure
				// means a broken build, so fall back to table green.
				return &image.Uniform{C: cardGreenDark}
			}
			return img
		}
		placementPlate = decode(assets.StatsCardPlacementPlate)
		victoryPlate = decode(assets.StatsCardVictoryPlate)
	})
	if victory {
		return victoryPlate
	}
	return placementPlate
}
