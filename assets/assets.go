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

var StartThumb = decodeB64("start thumb", startThumbB64)

// StatsCardPlacementPlate and StatsCardVictoryPlate are the blank
// template cards Gabriel supplied on 2026-12-29 (1280x367 JPEG each,
// cropped from his 1648x944 reference): felt, decorative corner cards,
// empty stat boxes with icons, avatar ring and the Portuguese mode
// badge. Text, numbers and photo are drawn in code per player at the
// coordinates he supplied, so labels follow the user's language; for
// non-Portuguese players the badge is covered and redrawn translated.
// Stored base64 like the thumb.
//
//go:embed statscard/placement.jpg.b64
var statsCardPlacementB64 string

//go:embed statscard/victory.jpg.b64
var statsCardVictoryB64 string

var StatsCardPlacementPlate = decodeB64("stats card placement plate", statsCardPlacementB64)
var StatsCardVictoryPlate = decodeB64("stats card victory plate", statsCardVictoryB64)

func decodeB64(name, encoded string) []byte {
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(encoded, "\n", ""))
	if err != nil {
		panic("assets: invalid " + name + ": " + err.Error())
	}
	return raw
}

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
