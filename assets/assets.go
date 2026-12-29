// Package assets embeds the static images and fonts used by the stats card.
// Embedding keeps the runtime image free of filesystem dependencies.
package assets

import (
	_ "embed"
	"encoding/base64"
	"strings"
)

// StartThumb is the cover image of the private /start rich message
// (1280x720 JPEG, approved 2026-12-29). It is stored base64-encoded so
// the repository write route, which only carries UTF-8 text, can ship
// it; decoding happens once at startup.
//
//go:embed start/thumb.jpg.b64
var startThumbB64 string

var StartThumb = decodeStartThumb()

func decodeStartThumb() []byte {
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(startThumbB64, "\n", ""))
	if err != nil {
		panic("assets: invalid start thumb: " + err.Error())
	}
	return raw
}

// StatsCard is the clean background of the /stats card (1672x941 PNG).
//
//go:embed stickers/stats/card.png
var StatsCard []byte

// StatsFont is DejaVu Sans Bold, used for the dynamic text on the card. The
// font carries accented Portuguese characters and the masculine ordinal.
//
//go:embed fonts/DejaVuSans-Bold.ttf
var StatsFont []byte

// Extra fonts used by the rich renderer for glyphs DejaVu does not carry.
// They are OFL-licensed; see fonts/LICENSE-Noto-AND-STIX.txt.
//
//go:embed fonts/NotoSansSinhala.ttf
var SinhalaFont []byte

//go:embed fonts/NotoColorEmoji.ttf
var ColorEmojiFont []byte

//go:embed fonts/STIXTwoMath.otf
var MathFont []byte
