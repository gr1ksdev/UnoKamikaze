package telegram

import (
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

func TestSwapBlockMenuShowsCardsAndProtectsTokens(t *testing.T) {
	renderer := NewRenderer(nil)
	renderer.SetBotID(999)
	renderer.userCache.Put(1, "Attacker", "")
	renderer.userCache.Put(2, "Victim", "")
	renderer.userCache.Put(3, "Next", "")
	tokens := NewTokenStore(100, 100, time.Now, nil)
	h := NewInlineHandler(newMockBotAPI(), nil, renderer, tokens, time.Minute, nil, nil)
	view := game.PlayerGameView{
		PlayerID: 2,
		Hand: []game.CardView{
			{Card: uno.Card{ID: "blue", Color: uno.Blue, Rank: uno.Nine}},
			{Card: uno.Card{ID: "skip", Color: uno.Red, Rank: uno.Skip}},
		},
		Public: game.PublicGameView{
			GameID: "g", ChatID: -100, Revision: 7, Phase: uno.BlockingSwap,
			CurrentTurn: 1, ColorChooserID: 1, BlockTargetID: 2, BlockTurnID: 3, BlockColor: uno.Red,
		},
	}

	// The target sees its hand as stickers: the pass sticker hands the cards
	// over, the matching Skip blocks and the other card is grey.
	results, next := h.swapBlockResults(i18n.PT, 2, view, "")
	if next != "" || len(results) != 3 {
		t.Fatalf("expected two cards and the permit sticker: %d, next=%q", len(results), next)
	}
	var block, allow *telego.InlineQueryResultCachedSticker
	greys := 0
	for _, result := range results {
		sticker, ok := result.(*telego.InlineQueryResultCachedSticker)
		if !ok {
			t.Fatalf("block menu should use stickers only: %+v", result)
		}
		switch sticker.StickerFileID {
		case GetCardStickerID(uno.Card{Color: uno.Red, Rank: uno.Skip}):
			block = sticker
		case Stickers["option_pass"]:
			allow = sticker
		case GetCardStickerGreyID(uno.Card{Color: uno.Blue, Rank: uno.Nine}):
			greys++
			if !strings.HasPrefix(sticker.ID, "grey_") {
				t.Fatalf("non-Skip card is actionable: %+v", sticker)
			}
		default:
			t.Fatalf("unexpected sticker: %+v", sticker)
		}
	}
	if block == nil || allow == nil || greys != 1 {
		t.Fatalf("expected Skip, permit and one grey card: %+v", results)
	}
	first := results[0].(*telego.InlineQueryResultCachedSticker)
	if first.StickerFileID != Stickers["option_pass"] {
		t.Fatalf("hand-off sticker must come first: %+v", first)
	}

	if _, status := tokens.ConsumeAction(block.ID, 1); status != ConsumeUserMismatch {
		t.Fatalf("attacker consumed the target's block token: %v", status)
	}
	for _, tc := range []struct {
		id   string
		kind uno.ActionType
	}{
		{block.ID, uno.BlockSwap},
		{allow.ID, uno.PassHand},
	} {
		token, status := tokens.ConsumeAction(tc.id, 2)
		if status != ConsumeOK || token.Action.Type != tc.kind || token.Action.Revision != 7 || token.ChatID != -100 {
			t.Fatalf("bad block token: %+v, %v", token, status)
		}
	}

	waiting, _ := h.swapBlockResults(i18n.PT, 1, view, "")
	if len(waiting) != 2 || !strings.HasPrefix(waiting[0].(*telego.InlineQueryResultArticle).ID, "wait_") {
		t.Fatalf("attacker should see a waiting notice and their own hand: %+v", waiting)
	}
	if strings.Contains(waiting[0].(*telego.InlineQueryResultArticle).Description, "skip") {
		t.Fatal("target's card leaked to the attacker")
	}

	// The victim is called to decide with a real mention: they were already
	// named publicly when chosen and the window opens with or without the
	// Skip, so this reveals nothing about their hand. The attacker and the
	// next player get no real mention during the window, and no message
	// names the Skip card or its colour.
	if !strings.Contains(renderer.PlayerLink(i18n.PT, 2, view.Public), "id=2") {
		t.Fatal("the victim should be mentioned as the decision holder")
	}
	for _, id := range []uno.PlayerID{1, 3} {
		if !strings.Contains(renderer.PlayerLink(i18n.PT, id, view.Public), "id=999") {
			t.Fatalf("block window exposed a real mention for %d", id)
		}
	}
	offer := renderer.RenderActionConfirmation(i18n.PT, 1, uno.Action{Type: uno.ChooseColor, Color: uno.Red}, game.Outcome{
		View:   view.Public,
		Events: []uno.Event{{Type: uno.SwapBlockRequired, PlayerID: 2, Color: uno.Red}},
	})
	if !strings.Contains(offer, "Victim</a>, entregue sua mão ou bloqueie a troca:") ||
		strings.Contains(offer, "Vez de:") || strings.Contains(offer, "Next") ||
		strings.Contains(offer, "🚫") || strings.Contains(offer, "Vermelho") {
		t.Fatalf("wrong block-window message: %s", offer)
	}
	// The detailed state names the same decider as the group announcement,
	// without citing the block card or its colour and without calling the
	// next player.
	if state := renderer.RenderPublicState(i18n.PT, view.Public); !strings.Contains(state, "Aguardando") ||
		!strings.Contains(state, "Victim</a> entregar a mão ou bloquear a troca!") ||
		strings.Contains(state, "Vez de:") || strings.Contains(state, "Next") ||
		strings.Contains(state, "🚫") || strings.Contains(state, "Vermelho") {
		t.Fatalf("wrong public state: %s", state)
	}
	blocked := renderer.RenderActionConfirmation(i18n.PT, 2, uno.Action{Type: uno.BlockSwap}, game.Outcome{
		View:   view.Public,
		Events: []uno.Event{{Type: uno.SwapBlocked, PlayerID: 2, TargetID: 1}},
	})
	if !strings.Contains(blocked, "bloqueou a troca") {
		t.Fatalf("wrong block result message: %s", blocked)
	}
	passed := renderer.RenderActionConfirmation(i18n.PT, 2, uno.Action{Type: uno.PassHand}, game.Outcome{
		View:   view.Public,
		Events: []uno.Event{{Type: uno.HandsPassed, PlayerID: 2, TargetID: 1}, {Type: uno.HandsSwapped, PlayerID: 1, TargetID: 2}},
	})
	if !strings.Contains(passed, "passou a mão") {
		t.Fatalf("wrong hand-off message: %s", passed)
	}
}

func TestSwapHandOffAvailableWithoutTheBlockCard(t *testing.T) {
	renderer := NewRenderer(nil)
	renderer.SetBotID(999)
	renderer.userCache.Put(2, "Victim", "")
	tokens := NewTokenStore(100, 100, time.Now, nil)
	h := NewInlineHandler(newMockBotAPI(), nil, renderer, tokens, time.Minute, nil, nil)
	view := game.PlayerGameView{
		PlayerID: 2,
		Hand: []game.CardView{
			{Card: uno.Card{ID: "blue", Color: uno.Blue, Rank: uno.Nine}},
			{Card: uno.Card{ID: "yellow", Color: uno.Yellow, Rank: uno.Skip}},
		},
		Public: game.PublicGameView{
			GameID: "g", ChatID: -100, Revision: 7, Phase: uno.BlockingSwap,
			BlockTargetID: 2, BlockColor: uno.Red,
		},
	}
	results, _ := h.swapBlockResults(i18n.PT, 2, view, "")
	if len(results) != 3 {
		t.Fatalf("expected hand-off plus two grey cards: %d", len(results))
	}
	first := results[0].(*telego.InlineQueryResultCachedSticker)
	if first.StickerFileID != Stickers["option_pass"] {
		t.Fatalf("hand-off sticker must come first: %+v", first)
	}
	token, status := tokens.ConsumeAction(first.ID, 2)
	if status != ConsumeOK || token.Action.Type != uno.PassHand {
		t.Fatalf("bad hand-off token: %+v, %v", token, status)
	}
	for _, result := range results[1:] {
		card := result.(*telego.InlineQueryResultCachedSticker)
		if !strings.HasPrefix(card.ID, "grey_") {
			t.Fatalf("card without the Skip should be grey: %+v", card)
		}
	}
}

func TestSwapTargetSelectionAnnouncesTheColorStep(t *testing.T) {
	r := NewRenderer(nil)
	r.SetBotID(999)
	r.userCache.Put(1, "Alice", "")
	r.userCache.Put(2, "Bob", "")
	view := game.PublicGameView{
		GameID: "g", ChatID: -100, Revision: 7, Phase: uno.ChoosingColor,
		CurrentTurn: 1, ColorChooserID: 1, SwapPending: true,
	}
	out := game.Outcome{
		View:   view,
		Events: []uno.Event{{Type: uno.ColorChoiceRequired, PlayerID: 1}},
	}
	// The target-selection action itself only announces the pending colour,
	// in the same format as a wild, without a redundant turn line.
	text := r.RenderActionConfirmation(i18n.PT, 1, uno.Action{Type: uno.ChoosePlayer, TargetID: 2}, out)
	if !strings.Contains(text, "🎨 ") || !strings.Contains(text, ", escolha uma cor:") || strings.Contains(text, "Vez de:") {
		t.Fatalf("missing colour-step message: %s", text)
	}
	if !strings.Contains(r.PlayerLink(i18n.PT, 1, view), "id=1") {
		t.Fatal("wrong mention for the colour chooser")
	}
}

// TestSwapFlowNarratorCallsEveryDecision walks the whole swap flow and pins
// the narrator message at each step: every pending decision is called by
// name, with no redundant turn line, until the turn resumes.
func TestSwapFlowNarratorCallsEveryDecision(t *testing.T) {
	r := NewRenderer(nil)
	r.SetBotID(999)
	r.userCache.Put(1, "Alice", "")
	r.userCache.Put(2, "Bob", "")
	r.userCache.Put(3, "Next", "")
	base := game.PublicGameView{GameID: "g", ChatID: -100, Revision: 7, CurrentTurn: 1}

	// Playing the swap card asks for the target (or keeping the hand).
	v := base
	v.Phase = uno.ChoosingPlayer
	v.PlayerChooserID = 1
	text := r.RenderActionConfirmation(i18n.PT, 1, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v})
	if !strings.Contains(text, "🔀 ") || !strings.Contains(text, "Alice</a>, escolha com quem trocar (ou mantenha a mão):") ||
		strings.Contains(text, "Vez de:") || !strings.Contains(text, "id=1") {
		t.Fatalf("wrong target-choice message: %s", text)
	}

	// Choosing a target — or keeping the hand — asks for the colour.
	v = base
	v.Phase = uno.ChoosingColor
	v.ColorChooserID = 1
	v.SwapPending = true
	for _, action := range []uno.Action{
		{Type: uno.ChoosePlayer, TargetID: 2},
		{Type: uno.KeepHand},
	} {
		text = r.RenderActionConfirmation(i18n.PT, 1, action, game.Outcome{View: v})
		if !strings.Contains(text, "Alice</a>, escolha uma cor:") || strings.Contains(text, "Vez de:") {
			t.Fatalf("wrong colour-choice message for %v: %s", action.Type, text)
		}
	}

	// Choosing the colour opens the block window and calls the target.
	v = base
	v.Phase = uno.BlockingSwap
	v.ColorChooserID = 1
	v.BlockTargetID = 2
	v.BlockTurnID = 3
	v.BlockColor = uno.Red
	text = r.RenderActionConfirmation(i18n.PT, 1, uno.Action{Type: uno.ChooseColor, Color: uno.Red}, game.Outcome{
		View:   v,
		Events: []uno.Event{{Type: uno.SwapBlockRequired, PlayerID: 2, TargetID: 1, Color: uno.Red}},
	})
	if !strings.Contains(text, "Bob</a>, entregue sua mão ou bloqueie a troca:") ||
		strings.Contains(text, "Vez de:") || !strings.Contains(text, "id=2") {
		t.Fatalf("wrong block-window message: %s", text)
	}

	// Either resolution announces the outcome and the resumed turn.
	v = base
	v.Phase = uno.TakingTurn
	v.CurrentTurn = 3
	passed := r.RenderActionConfirmation(i18n.PT, 2, uno.Action{Type: uno.PassHand}, game.Outcome{
		View:   v,
		Events: []uno.Event{{Type: uno.HandsPassed, PlayerID: 2, TargetID: 1}, {Type: uno.HandsSwapped, PlayerID: 1, TargetID: 2}},
	})
	if !strings.Contains(passed, "passou a mão") || !strings.Contains(passed, "Vez de:") || !strings.Contains(passed, "Next") {
		t.Fatalf("wrong hand-off resolution message: %s", passed)
	}
	blocked := r.RenderActionConfirmation(i18n.PT, 2, uno.Action{Type: uno.BlockSwap}, game.Outcome{
		View:   v,
		Events: []uno.Event{{Type: uno.SwapBlocked, PlayerID: 2, TargetID: 1}},
	})
	if !strings.Contains(blocked, "bloqueou a troca") || !strings.Contains(blocked, "Vez de:") || !strings.Contains(blocked, "Next") {
		t.Fatalf("wrong block resolution message: %s", blocked)
	}
}
