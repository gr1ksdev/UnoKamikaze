package telegram

import (
	"fmt"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"regexp"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

func polishFixture() (*Renderer, game.PublicGameView) {
	c := NewUserCache(20)
	c.Put(11, "Freddy", "")
	c.Put(22, "Mezi", "")
	c.Put(33, "Jeesttin", "")
	c.Put(44, "Novo", "")
	r := NewRenderer(c)
	r.SetBotID(999)
	return r, game.PublicGameView{Phase: uno.TakingTurn, CurrentTurn: 22, Direction: 1, ActiveColor: uno.Red, Rules: uno.CaseiroRules(), TopCard: &uno.Card{Color: uno.Red, Rank: uno.Four}, Order: []uno.PlayerID{11, 22, 33}, Players: []game.PublicPlayer{{ID: 11, Active: true, CardCount: 3}, {ID: 22, Active: true, CardCount: 3}, {ID: 33, Active: true, CardCount: 3}}}
}
func plainGameplay(s string) string { return regexp.MustCompile(`<[^>]+>`).ReplaceAllString(s, "") }
func requireGameplay(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, fragment := range want {
		if !strings.Contains(text, fragment) {
			t.Fatalf("missing %q in %s", fragment, text)
		}
	}
}
func TestGameplayCardColorAndPenalty(t *testing.T) {
	for _, rules := range []uno.Rules{uno.BotRules(), uno.CaseiroRules()} {
		for _, rank := range []uno.Rank{uno.Four, uno.Skip, uno.Reverse, uno.DrawTwo, uno.Wild, uno.WildDrawFour, uno.SwapHands} {
			t.Run(fmt.Sprintf("caseiro=%v/rank=%d", rules.AllowSwapHands, rank), func(t *testing.T) {
				r, v := polishFixture()
				v.Rules = rules
				v.TopCard.Rank = rank
				colorless := rank == uno.Wild || rank == uno.WildDrawFour || rank == uno.SwapHands
				if colorless {
					v.TopCard.Color = uno.NoColor
				}
				if rank == uno.DrawTwo || rank == uno.WildDrawFour {
					v.DrawCounter = 6
				}
				text := plainGameplay(r.RenderPublicState(i18n.PT, v))
				requireGameplay(t, text, "🃏 Topo:", "Vez de: Mezi", "👥 Mezi (3) → Jeesttin (3) → Freddy (3)")
				if strings.Contains(text, "🎨 Cor:") != colorless {
					t.Fatalf("wrong color visibility: %s", text)
				}
				if v.DrawCounter > 0 {
					requireGameplay(t, text, "⚠️ Compra acumulada: 6 cartas")
				}
				for _, obsolete := range []string{"Cor ativa", "Carta no topo", "Jogadores em jogo", "Penalidade acumulada", "Colocações:", " | "} {
					if strings.Contains(text, obsolete) {
						t.Fatalf("obsolete %q: %s", obsolete, text)
					}
				}
			})
		}
	}
}
func TestGameplayOrderFollowsDirectionAndLateJoin(t *testing.T) {
	for _, dir := range []int{1, -1} {
		r, v := polishFixture()
		v.Direction = dir
		want := "👥 Mezi (3) → Jeesttin (3) → Freddy (3)"
		if dir < 0 {
			want = "👥 Mezi (3) → Freddy (3) → Jeesttin (3)"
		}
		requireGameplay(t, plainGameplay(r.RenderPublicState(i18n.PT, v)), want)
		// Physical insertion before current clockwise; after current counter-clockwise.
		if dir > 0 {
			v.Order = []uno.PlayerID{11, 44, 22, 33}
		} else {
			v.Order = []uno.PlayerID{11, 22, 44, 33}
		}
		v.Players = append(v.Players, game.PublicPlayer{ID: 44, Active: true, CardCount: 7})
		requireGameplay(t, plainGameplay(r.RenderPublicState(i18n.PT, v)), want+" → Novo (7)")
		v.Players[0].Active = false
		text := plainGameplay(r.RenderPublicState(i18n.PT, v))
		if strings.Contains(text, "Freddy") {
			t.Fatal("finished player remains in active order", text)
		}
	}
}
func TestGameplayActionEffectResultAndFinish(t *testing.T) {
	r, v := polishFixture()
	out := game.Outcome{View: v, Events: []uno.Event{{Type: uno.DirectionChanged, Direction: -1}, {Type: uno.PlayerSkipped, PlayerID: 33}, {Type: uno.PlayerWon, PlayerID: 11, Position: 1}}}
	out.View.TopCard = &uno.Card{Color: uno.Yellow, Rank: uno.Reverse}
	out.View.Placements = []uno.Placement{{PlayerID: 11, Position: 1, WentOut: true}}
	out.View.Order = []uno.PlayerID{22, 33}
	out.View.Players[0].Active = false
	text := plainGameplay(r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: uno.PlayCard}, out))
	requireGameplay(t, text, "Vez de: Mezi")
	if strings.Contains(text, "👥") {
		t.Fatalf("turn message must not carry the order line: %s", text)
	}
	if strings.Contains(text, "jogou") || strings.Contains(text, "invertido") || strings.Contains(text, "pulado") {
		t.Fatalf("confirmation carried the action line: %s", text)
	}
	if strings.Contains(text, "🏅 Classificação") || strings.Contains(text, "🃏 Topo:") {
		t.Fatalf("running confirmation carried the detailed state: %s", text)
	}
	// Without a DirectionChanged event a Skip must not invent a reversal.
	out.Events = []uno.Event{{Type: uno.PlayerSkipped, PlayerID: 33}}
	out.View.TopCard = &uno.Card{Color: uno.Red, Rank: uno.Skip}
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: uno.PlayCard}, out))
	if strings.Contains(text, "sentido foi invertido") {
		t.Fatal(text)
	}
	requireGameplay(t, text, "Vez de: Mezi")
	out.View.Closed = true
	out.View.Phase = uno.Finished
	out.View.CloseReason = game.Completed
	out.View.Placements = []uno.Placement{{PlayerID: 11, Position: 1}, {PlayerID: 22, Position: 2}, {PlayerID: 33, Position: 3}, {PlayerID: 44, Position: 4}}
	out.Events = append(out.Events, uno.Event{Type: uno.PlayerWon, PlayerID: 22, Position: 2})
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.PlayCard}, out))
	requireGameplay(t, text, "🏆 Partida encerrada\n\n🥇 Freddy\n🥈 Mezi\n🥉 Jeesttin\n4. Novo")
	if strings.Count(text, "Partida encerrada") != 1 || strings.Contains(text, "chegou ao fim") || strings.Contains(text, "🎯 Vez:") || strings.Contains(text, "👥") {
		t.Fatal(text)
	}
	// The final message carries placements, not per-event winner sentences.
	for position := 1; position <= 5; position++ {
		out.Events = []uno.Event{{Type: uno.PlayerWon, PlayerID: 22, Position: position}}
		text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.PlayCard}, out))
		requireGameplay(t, text, "🏆 Partida encerrada")
	}
}
func TestGameplayChoicesMentionsEscapingAndPlacements(t *testing.T) {
	r, v := polishFixture()
	r.userCache.Put(11, "Freddy <&>", "")
	for _, phase := range []uno.Phase{uno.TakingTurn, uno.ChoosingColor, uno.ChoosingPlayer} {
		v.Phase = phase
		v.ColorChooserID = 22
		v.PlayerChooserID = 22
		text := r.RenderPublicState(i18n.PT, v)
		assertMentionTargets(t, text, r.userCache, 22, 999)
		requireGameplay(t, text, "Freddy &lt;&amp;&gt;")
		if phase == uno.ChoosingPlayer {
			requireGameplay(t, text, "escolher com quem trocar ou manter a mão")
		}
		if phase == uno.ChoosingColor {
			requireGameplay(t, text, "escolher a cor")
		}
	}
	v.Phase = uno.TakingTurn
	v.CurrentTurn = 33
	v.TopCard = &uno.Card{Color: uno.NoColor, Rank: uno.WildDrawFour}
	v.ActiveColor = uno.Yellow
	v.DrawCounter = 4
	text := r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.ChooseColor, Color: uno.Yellow}, game.Outcome{View: v})
	assertMentionTargets(t, text, r.userCache, 33, 999)
	requireGameplay(t, plainGameplay(text), "Vez de: Jeesttin")
	v.TopCard = &uno.Card{Color: uno.NoColor, Rank: uno.SwapHands}
	v.DrawCounter = 0
	text = r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.ChooseColor, Color: uno.Yellow}, game.Outcome{View: v, Events: []uno.Event{{Type: uno.HandsSwapped, PlayerID: 22, TargetID: 11}}})
	assertMentionTargets(t, text, r.userCache, 33, 999)
	requireGameplay(t, plainGameplay(text), "Vez de: Jeesttin")
	v.Placements = []uno.Placement{{PlayerID: 11, Position: 1}, {PlayerID: 22, Position: 2}}
	v.Order = []uno.PlayerID{33}
	v.Players[0].Active = false
	v.Players[1].Active = false
	text = plainGameplay(r.RenderPublicState(i18n.PT, v))
	requireGameplay(t, text, "🏅 Classificação\n🥇 Freddy &lt;&amp;&gt;\n🥈 Mezi", "👥 Jeesttin (3)")
	if strings.Contains(text, " | ") {
		t.Fatal(text)
	}
}

func TestConfirmationNarratesDrawAndAccumulatedPenalty(t *testing.T) {
	r, v := polishFixture()

	// A voluntary buy never moves the turn by itself; even a hand-built
	// outcome pointing at the next player gets no pass narration.
	v.CurrentTurn = 33
	v.DrawCounter = 0
	out := game.Outcome{View: v, Events: []uno.Event{
		{Type: uno.CardsDrawn, PlayerID: 22, Count: 1},
		{Type: uno.TurnChanged, PlayerID: 33},
	}}
	text := plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.DrawCard}, out))
	requireGameplay(t, text, "Vez de: Jeesttin")
	if strings.Contains(text, "comprou e passou") {
		t.Fatalf("voluntary buy was narrated as an automatic pass: %s", text)
	}
	if strings.Contains(text, "Compra acumulada") {
		t.Fatalf("accumulated line leaked into a plain buy: %s", text)
	}

	// Playable drawn card retained the turn: no pass narration.
	v.CurrentTurn = 22
	out.View = v
	out.Events = []uno.Event{{Type: uno.CardsDrawn, PlayerID: 22, Count: 1}}
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.DrawCard}, out))
	requireGameplay(t, text, "Ainda é sua Vez: Mezi")
	if strings.Contains(text, "passou a vez") {
		t.Fatalf("retained draw was narrated as a pass: %s", text)
	}

	// Paying a stack draws many cards at once: not the voluntary pass line.
	v.CurrentTurn = 33
	out.View = v
	out.Events = []uno.Event{
		{Type: uno.CardsDrawn, PlayerID: 22, Count: 6},
		{Type: uno.TurnChanged, PlayerID: 33},
	}
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.DrawCard}, out))
	requireGameplay(t, text, "Vez de: Jeesttin")
	if strings.Contains(text, "passou a vez") {
		t.Fatalf("stack payment narrated as voluntary pass: %s", text)
	}

	// A pending stack is stated right above the turn line.
	v.CurrentTurn = 22
	v.DrawCounter = 8
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	requireGameplay(t, text, "⚠️ Compra acumulada: 8 cartas\nVez de: Mezi")

	// While a stacked +4 still waits for its colour choice, the view carries
	// the effective total (engine 2 + pending 4), so the confirmation after
	// playing it must already announce 6 and ask the chooser for a colour,
	// without a redundant turn line.
	v.Phase = uno.ChoosingColor
	v.ColorChooserID = 22
	v.DrawCounter = 6
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if text != "⚠️ Compra acumulada: 6 cartas\n🎨 Mezi, escolha uma cor:" {
		t.Fatalf("unexpected +4 colour-choice message: %s", text)
	}
	if strings.Contains(text, "Compra acumulada: 2 cartas") {
		t.Fatalf("stale pre-stack counter leaked into colour choice: %s", text)
	}

	// A plain wild asks for the colour with nothing else around it.
	v.DrawCounter = 0
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if text != "🎨 Mezi, escolha uma cor:" {
		t.Fatalf("unexpected wild colour-choice message: %s", text)
	}
	v.Phase = uno.TakingTurn

	// A finished game never carries the accumulated line.
	v.Closed = true
	v.Phase = uno.Finished
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if strings.Contains(text, "Compra acumulada") {
		t.Fatalf("accumulated line leaked into final state: %s", text)
	}
}

// A wild flipped as the opening card leaves the first player choosing the
// colour, so the start announcement asks for it instead of naming a turn.
// A normal opening keeps the plain turn line. (+4 and swap cards are never
// flipped as the opening card, so there is no opening draw counter here.)
func TestStartFlowAsksForColourOnWildOpening(t *testing.T) {
	r, v := polishFixture()
	api := newMockBotAPI()

	v.Phase = uno.ChoosingColor
	v.ColorChooserID = 22
	v.TopCard = &uno.Card{Color: uno.NoColor, Rank: uno.Wild}
	sendStartFlow(withLanguage(t.Context(), i18n.PT), api, r, -100, v)
	if got := plainGameplay(api.LastSentMessage()); got != "🚀 Partida iniciada!\n\n🎨 Mezi, escolha uma cor:" {
		t.Fatalf("unexpected wild-opening start message: %s", got)
	}

	v.Phase = uno.TakingTurn
	v.TopCard = &uno.Card{Color: uno.Red, Rank: uno.Four}
	sendStartFlow(withLanguage(t.Context(), i18n.PT), api, r, -100, v)
	if got := plainGameplay(api.LastSentMessage()); got != "🚀 Partida iniciada!\n\nVez de: Mezi" {
		t.Fatalf("unexpected normal start message: %s", got)
	}
}
