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

// StatsCardPlates are the eight blank template cards Gabriel approved
// on 2026-12-29: one per ranking mode (Colocação/Vitória) and medal
// (gold, silver, bronze, none — the medal is printed on the plate).
// Normalized to 1849x544 JPEG; text, numbers and photo are drawn in
// code per player at his measured coordinates, so labels follow the
// user's language; for non-Portuguese players the printed mode badge
// is covered and redrawn translated. Stored base64 like the thumb.
//
//go:embed statscard/placement-gold.jpg.b64
var statsCardPlacementGoldB64 string

//go:embed statscard/placement-silver.jpg.b64
var statsCardPlacementSilverB64 string

//go:embed statscard/placement-bronze.jpg.b64
var statsCardPlacementBronzeB64 string

//go:embed statscard/placement-none.jpg.b64
var statsCardPlacementNoneB64 string

//go:embed statscard/victory-gold.jpg.b64
var statsCardVictoryGoldB64 string

//go:embed statscard/victory-silver.jpg.b64
var statsCardVictorySilverB64 string

//go:embed statscard/victory-bronze.jpg.b64
var statsCardVictoryBronzeB64 string

//go:embed statscard/victory-none.jpg.b64
var statsCardVictoryNoneB64 string

// StatsCardPlates[victory][medal], medal: 0 gold, 1 silver, 2 bronze,
// 3 none.
var StatsCardPlates = [2][4][]byte{
	{
		decodeB64("stats card placement gold", statsCardPlacementGoldB64),
		decodeB64("stats card placement silver", statsCardPlacementSilverB64),
		decodeB64("stats card placement bronze", statsCardPlacementBronzeB64),
		decodeB64("stats card placement none", statsCardPlacementNoneB64),
	},
	{
		decodeB64("stats card victory gold", statsCardVictoryGoldB64),
		decodeB64("stats card victory silver", statsCardVictorySilverB64),
		decodeB64("stats card victory bronze", statsCardVictoryBronzeB64),
		decodeB64("stats card victory none", statsCardVictoryNoneB64),
	},
}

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
