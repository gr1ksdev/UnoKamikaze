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
		Name:     "Senzu",
		Subtitle: "🥈 2º lugar · Grupo: Amigos do Uno",
		Badge:    "Ranking · Colocação",
		Stats: [7]RankingStat{
			{Icon: "⭐", Value: "128,4", Label: "Pontos no mês"},
			{Icon: "🎮", Value: "47", Label: "Partidas"},
			{Icon: "🏆", Value: "18", Label: "Vitórias"},
			{Icon: "📈", Value: "2,7", Label: "Pontos por partida"},
			{Icon: "👥", Value: "2,3", Label: "Posição média"},
			{Icon: "🔥", Value: "5", Label: "Sequência atual"},
			{Icon: "🎖️", Value: "4x", Label: "Último lugar"},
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
	// The table is green: centre pixel must be green-dominant.
	r, g, b, _ := img.At(outputWidth/2, 320).RGBA()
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
