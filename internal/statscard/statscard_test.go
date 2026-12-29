package statscard

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func sampleCard() RankingCardData {
	return RankingCardData{
		Name:            "Senzu",
		Subtitle:        "2º lugar · Grupo: Amigos do Uno",
		Rank:            2,
		Badge:           "Ranking · Colocação",
		BadgeInTemplate: true,
		Stats: [7]RankingStat{
			{Icon: "⭐", Value: "128,4", Label: "Pontos no Mês"},
			{Icon: "🎮", Value: "47", Label: "Partidas"},
			{Icon: "🏆", Value: "18", Label: "Vitórias"},
			{Icon: "📈", Value: "2,7", Label: "Pts / Partida"},
			{Icon: "👥", Value: "2,3", Label: "Pos. Média"},
			{Icon: "🔥", Value: "5", Label: "Seq. Atual"},
			{Icon: "🎖️", Value: "4x", Label: "Último Lugar"},
		},
	}
}

func TestRankingCardTokenChangesWithVisualData(t *testing.T) {
	base := sampleCard()
	token := RankingCardToken(base)
	if token == "" || token != RankingCardToken(base) {
		t.Fatal("token must be stable for identical data")
	}
	changed := base
	changed.Stats[0].Value = "129,0"
	if RankingCardToken(changed) == token {
		t.Fatal("token must change when a value changes")
	}
	changed = base
	changed.Victory = true
	if RankingCardToken(changed) == token {
		t.Fatal("token must change when the template plate changes")
	}
	changed = base
	changed.Rank = 1
	if RankingCardToken(changed) == token {
		t.Fatal("token must change when the medal changes")
	}
	changed = base
	changed.Avatar = []byte("photo")
	if RankingCardToken(changed) == token {
		t.Fatal("token must change when the avatar changes")
	}
}

func TestRenderRankingCard(t *testing.T) {
	start := time.Now()
	data, err := RenderRankingCard(sampleCard())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("render took %s, %d bytes", time.Since(start), len(data))
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != outputWidth || img.Bounds().Dy() != outputHeight {
		t.Fatalf("unexpected size: %v", img.Bounds())
	}
	// Gabriel's blank template is the plate: red card top-left,
	// blue card on the right edge.
	if r, g, _, _ := img.At(80, 60).RGBA(); r>>8 < 150 || g>>8 > 110 {
		t.Fatalf("top-left corner card not red: %d %d", r>>8, g>>8)
	}
	if r, _, b, _ := img.At(outputWidth-130, 250).RGBA(); b>>8 < 120 || r>>8 > 110 {
		t.Fatalf("right corner card not blue: %d %d", r>>8, b>>8)
	}
	// The table is green: centre pixel must be green-dominant.
	r, g, b, _ := img.At(1250, 140).RGBA()
	if g>>8 < 40 || g <= r || g <= b {
		t.Fatalf("centre pixel not green: %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestRenderRankingCardWithAvatarAndFallback(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			photo.Set(x, y, color.RGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, photo); err != nil {
		t.Fatal(err)
	}
	for _, avatar := range [][]byte{buf.Bytes(), []byte("not an image"), nil} {
		card := sampleCard()
		card.Avatar = avatar
		if _, err := RenderRankingCard(card); err != nil {
			t.Fatalf("avatar %q: %v", avatar[:min(len(avatar), 4)], err)
		}
	}
}

func BenchmarkRenderRankingCard(b *testing.B) {
	card := sampleCard()
	for i := 0; i < b.N; i++ {
		if _, err := RenderRankingCard(card); err != nil {
			b.Fatal(err)
		}
	}
}

// The Vitória plate renders, and a translated badge is covered and
// redrawn instead of leaving the Portuguese badge printed on the plate.
func TestRenderRankingCardVictoryTranslatedBadge(t *testing.T) {
	card := sampleCard()
	card.Victory = true
	card.Badge = "Рейтинг · Победы"
	card.BadgeInTemplate = false
	data, err := RenderRankingCard(card)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != outputWidth || img.Bounds().Dy() != outputHeight {
		t.Fatalf("unexpected size: %v", img.Bounds())
	}
}

// The medal is printed on the plate: rank picks the gold, silver or
// bronze template, and 4th place on uses the no-medal template.
func TestRenderRankingCardMedalByRank(t *testing.T) {
	centre := image.Pt(normX(0.2115), normY(0.43))
	for rank, want := range map[int]func(r, g, b uint32) bool{
		1: func(r, g, b uint32) bool { return r > g && g > b && r>>8 > 150 },           // gold
		2: func(r, g, b uint32) bool { return r>>8 > 130 && g>>8 > 130 && b>>8 > 130 }, // silver
		3: func(r, g, b uint32) bool { return r > g && g > b && b>>8 < 170 },           // bronze
	} {
		card := sampleCard()
		card.Rank = rank
		raw, err := RenderRankingCard(card)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := img.At(centre.X, centre.Y).RGBA()
		if !want(r, g, b) {
			t.Errorf("rank %d medal centre pixel = %d %d %d", rank, r>>8, g>>8, b>>8)
		}
	}
	for rank, want := range map[int]int{1: 0, 2: 1, 3: 2, 0: 3, 4: 3, 9: 3} {
		if got := medalIndex(rank); got != want {
			t.Errorf("medalIndex(%d) = %d, want %d", rank, got, want)
		}
	}
	// Every mode/medal plate renders at the template size.
	for _, victory := range []bool{false, true} {
		for _, rank := range []int{1, 2, 3, 4} {
			card := sampleCard()
			card.Victory = victory
			card.Rank = rank
			raw, err := RenderRankingCard(card)
			if err != nil {
				t.Fatalf("victory=%v rank=%d: %v", victory, rank, err)
			}
			img, err := jpeg.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != outputWidth || img.Bounds().Dy() != outputHeight {
				t.Fatalf("victory=%v rank=%d size %v", victory, rank, img.Bounds())
			}
		}
	}
}
