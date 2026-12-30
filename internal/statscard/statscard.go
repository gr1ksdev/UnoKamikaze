// Package statscard draws the monthly statistics card folded under
// /ranking, on the PNG template plates Gabriel approved on
// 2026-12-29. It has no Telegram or SQL dependency: callers supply
// localized labels, formatted values and an optional avatar image
// and receive JPEG bytes. The background plate is one of his eight
// blank templates (mode x medal); text, numbers and photo are drawn
// in code at his measured coordinates with the player's real data,
// so labels follow the user's language.
package statscard

import (
	"fmt"
	"image"
	_ "image/jpeg" // avatar decoder
	_ "image/png"  // avatar decoder
	"sync"

	"github.com/gr1ksdev/UnoKamikaze/assets"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

// Card size is the normalized size of Gabriel's PNG templates, so
// his art is never redrawn or softened by a second scaling pass.
const (
	outputWidth   = 1849
	outputHeight  = 544
	outputQuality = 90

	// TemplateVersion changes whenever the drawing code or output size
	// changes, so cached file_ids from an older build are not reused.
	TemplateVersion = "ranking-card-v6-no-group-label"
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
