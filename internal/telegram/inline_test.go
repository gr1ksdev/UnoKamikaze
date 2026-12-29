package telegram

import (
	"bytes"
	"context"
	"fmt"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

func TestInlineHandler_EmptyQuery_ZeroOneMultipleGames(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	// 1. Zero games
	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q1",
		From:  telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Alice"},
		Query: "",
	})

	if len(mockAPI.AnsweredInlines) != 1 {
		t.Fatalf("expected 1 answered inline query, got %d", len(mockAPI.AnsweredInlines))
	}
	res0 := mockAPI.AnsweredInlines[0].Results
	if len(res0) != 1 {
		t.Fatalf("expected 1 article result for zero games, got %d", len(res0))
	}
	article0, ok := res0[0].(*telego.InlineQueryResultArticle)
	if !ok || article0.ID != "no_game" {
		t.Errorf("expected no_game article ID, got %+v", res0[0])
	}

	// 2. One game
	out1, _ := svc.Create(ctx, game.Actor{PlayerID: 99, ChatID: -1001}, game.CreateRequest{ChatName: "Chat 1", Rules: uno.BotRules()})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 10, ChatID: -1001}, out1.View.GameID, uno.Action{Type: uno.JoinGame, PlayerID: 10, Revision: 0})

	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q2",
		From:  telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Alice"},
		Query: "",
	})

	if len(mockAPI.AnsweredInlines) != 2 {
		t.Fatalf("expected 2 answered inlines, got %d", len(mockAPI.AnsweredInlines))
	}
	res1 := mockAPI.AnsweredInlines[1].Results
	// In lobby phase: header only
	if len(res1) == 0 {
		t.Fatalf("expected hand/header results for single game, got 0")
	}

	// 3. Multiple games
	out2, _ := svc.Create(ctx, game.Actor{PlayerID: 99, ChatID: -1002}, game.CreateRequest{ChatName: "Chat 2", Rules: uno.BotRules()})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 10, ChatID: -1002}, out2.View.GameID, uno.Action{Type: uno.JoinGame, PlayerID: 10, Revision: 0})

	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q3",
		From:  telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Alice"},
		Query: "",
	})

	if len(mockAPI.AnsweredInlines) != 3 {
		t.Fatalf("expected 3 answered inlines, got %d", len(mockAPI.AnsweredInlines))
	}
	res2 := mockAPI.AnsweredInlines[2].Results
	if len(res2) == 0 {
		t.Fatal("expected the current game hand for a player with several games")
	}
	// The menu never exposes an internal identifier.
	for _, r := range res2 {
		if article, ok := r.(*telego.InlineQueryResultArticle); ok && strings.HasPrefix(article.ID, "select_") {
			t.Fatalf("game selector resurfaced: %+v", article)
		}
	}
}

func TestInlineHandler_PlayTurn_DrawAndPlayCard(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	// Create and start game with 2 players
	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	startOut, _ := svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	currentTurnPlayer := startOut.View.CurrentTurn

	// Player of the turn queries inline with context g_<gameID>
	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q_turn",
		From:  telego.User{LanguageCode: "pt-br", ID: int64(currentTurnPlayer), FirstName: "CurrentPlayer"},
		Query: "g_" + string(gameID),
	})

	if len(mockAPI.AnsweredInlines) == 0 {
		t.Fatalf("expected inline response")
	}
	results := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1].Results
	if len(results) < 2 {
		t.Fatalf("expected header + controls + hand cards, got %d results", len(results))
	}

	// Check that Draw sticker exists as a control and all results are clean stickers
	var drawToken string
	for _, r := range results {
		sticker, ok := r.(*telego.InlineQueryResultCachedSticker)
		if !ok {
			t.Fatalf("expected only sticker results for active hand, got %T", r)
		}
		if sticker.ReplyMarkup != nil {
			t.Errorf("expected clean sticker without ReplyMarkup, got: %#v", sticker.ReplyMarkup)
		}
		if sticker.StickerFileID == Stickers["option_draw"] {
			drawToken = sticker.ID
		}
	}
	if drawToken == "" {
		t.Fatalf("expected option_draw sticker in turn player inline results")
	}

	// Simulate player selecting Draw
	inlineHandler.HandleChosenInlineResult(ctx, &telego.ChosenInlineResult{
		ResultID:        drawToken,
		From:            telego.User{LanguageCode: "pt-br", ID: int64(currentTurnPlayer), FirstName: "CurrentPlayer"},
		InlineMessageID: "inl_draw_msg_1",
	})

	// Wait for dispatcher chat queue to execute task
	waitForCondition(t, "turn confirmation message", func() bool {
		return strings.Contains(mockAPI.LastSentMessage(), "Vez de:")
	})

	lastMsg := mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Vez de:") {
		t.Fatalf("expected turn confirmation message sent to group, got: %s", lastMsg)
	}

	// Verify sticker message was not cluttered with button edits
	if len(mockAPI.EditedMarkups) != 0 {
		t.Errorf("expected clean sticker without markup edits, got %d edits", len(mockAPI.EditedMarkups))
	}
}

func TestInlineHandler_StaleRevisionRejection(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	// Create and start game
	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	startOut, _ := svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	currentTurn := startOut.View.CurrentTurn

	// Create a token with old revision 1 (current revision is 3 after StartGame)
	staleToken, _ := tokens.CreateActionToken(currentTurn, gameID, -1001, uno.Action{
		Type:     uno.DrawCard,
		PlayerID: currentTurn,
		Revision: 1, // STALE!
	}, time.Minute)

	inlineHandler.HandleChosenInlineResult(ctx, &telego.ChosenInlineResult{
		ResultID:        staleToken,
		From:            telego.User{LanguageCode: "pt-br", ID: int64(currentTurn), FirstName: "CurrentPlayer"},
		InlineMessageID: "inl_stale_1",
	})

	waitForCondition(t, "stale selection notice", func() bool {
		return strings.Contains(mockAPI.LastSentMessage(), "Seleção antiga")
	})

	lastMsg := mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Seleção antiga") {
		t.Fatalf("expected stale notice sent to group, got: %s", lastMsg)
	}
	if !strings.Contains(lastMsg, "Vez de:") || !strings.Contains(lastMsg, "👥") {
		t.Fatalf("stale notice must carry the authoritative state, got: %s", lastMsg)
	}

	// Verify sticker message was not cluttered with button edits
	if len(mockAPI.EditedMarkups) != 0 {
		t.Errorf("expected clean sticker without markup edits, got %d edits", len(mockAPI.EditedMarkups))
	}
}

func TestInlineHandler_Pagination(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	// Create game
	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	startOut, _ := svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	currentTurn := startOut.View.CurrentTurn

	// Simulate drawing multiple times until hand has > 40 cards, or test pagination slicing logic
	// Each draw adds 1 card and keeps turn if card is not playable
	for i := 0; i < 40; i++ {
		rev := startOut.View.Revision + uint64(i)
		res, err := svc.Apply(ctx, game.Actor{PlayerID: currentTurn, ChatID: -1001}, gameID, uno.Action{
			Type:     uno.DrawCard,
			PlayerID: currentTurn,
			Revision: rev,
		})
		if err != nil {
			break
		}
		if res.View.CurrentTurn != currentTurn {
			currentTurn = res.View.CurrentTurn
		}
	}

	// Query inline for page 1
	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:     "q_page1",
		From:   telego.User{LanguageCode: "pt-br", ID: int64(currentTurn), FirstName: "P"},
		Query:  "g_" + string(gameID),
		Offset: "",
	})

	if len(mockAPI.AnsweredInlines) == 0 {
		t.Fatalf("expected inline response")
	}
	resp1 := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1]
	// If hand had > 40 cards, next offset should be set
	view, _ := svc.PlayerView(ctx, game.Actor{PlayerID: currentTurn}, gameID)
	if len(view.Hand) > 40 {
		if resp1.NextOffset == "" {
			t.Errorf("expected NextOffset to be set for > 40 cards in hand")
		}

		// Query page 2 using NextOffset
		inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
			ID:     "q_page2",
			From:   telego.User{LanguageCode: "pt-br", ID: int64(currentTurn), FirstName: "P"},
			Query:  "g_" + string(gameID),
			Offset: resp1.NextOffset,
		})
		resp2 := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1]
		if len(resp2.Results) == 0 {
			t.Errorf("expected page 2 to have cards")
		}
	}
}

func TestInlineHandler_ChoosingColorCleanV1Layout(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	startOut, _ := svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	// Find or draw a wild card for current turn
	curr := startOut.View.CurrentTurn
	var chooserID uno.PlayerID
	for i := 0; i < 50; i++ {
		pub, _ := svc.PublicView(ctx, gameID)
		if pub.Phase == uno.ChoosingColor {
			chooserID = pub.ColorChooserID
			break
		}
		curr = pub.CurrentTurn
		pv, _ := svc.PlayerView(ctx, game.Actor{PlayerID: curr}, gameID)
		var wildCardID uno.CardID
		var otherPlayableID uno.CardID
		for _, c := range pv.Hand {
			if c.Playable {
				if c.Card.Rank >= uno.Wild {
					wildCardID = c.Card.ID
					break
				} else if otherPlayableID == "" {
					otherPlayableID = c.Card.ID
				}
			}
		}
		if wildCardID != "" {
			res, err := svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   wildCardID,
				Revision: pub.Revision,
			})
			if err == nil && res.View.Phase == uno.ChoosingColor {
				chooserID = res.View.ColorChooserID
				break
			}
		} else if otherPlayableID != "" {
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   otherPlayableID,
				Revision: pub.Revision,
			})
		} else {
			if pv.DrawnCardID == "" {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.DrawCard,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			} else {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.PassTurn,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			}
		}
	}

	if chooserID == 0 {
		t.Skip("Could not trigger ChoosingColor within turn limit")
	}

	// 1. Query inline as the color chooser
	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q_choose_color",
		From:  telego.User{LanguageCode: "pt-br", ID: int64(chooserID), FirstName: "Chooser"},
		Query: "g_" + string(gameID),
	})

	results := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1].Results
	if len(results) != 5 {
		t.Fatalf("expected exactly 5 articles for chooser (4 colors + 1 hand), got %d results", len(results))
	}

	// Verify all 5 results are Articles, 0 stickers!
	for i, r := range results {
		art, ok := r.(*telego.InlineQueryResultArticle)
		if !ok {
			t.Fatalf("result %d is not article: %T", i, r)
		}
		if i < 4 {
			if art.Title != "Escolha sua cor" {
				t.Errorf("expected colour option at index %d, got %q", i, art.Title)
			}
		} else if art.Title != "Cartas (toque para estado do jogo):" {
			t.Errorf("expected hand summary last, got %q", art.Title)
		}
	}

	// 2. Query inline as non-chooser
	nonChooserID := uno.PlayerID(1)
	if chooserID == 1 {
		nonChooserID = 2
	}
	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q_non_chooser",
		From:  telego.User{LanguageCode: "pt-br", ID: int64(nonChooserID), FirstName: "NonChooser"},
		Query: "g_" + string(gameID),
	})

	ncResults := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1].Results
	if len(ncResults) != 2 {
		t.Fatalf("expected 2 non-chooser results (wait + hand summary), got %d", len(ncResults))
	}
	waitArt, ok := ncResults[0].(*telego.InlineQueryResultArticle)
	if !ok || waitArt.Title != "Aguardando escolha de cor" {
		t.Fatalf("expected 'Aguardando escolha de cor' article, got %+v", ncResults[0])
	}
	handArt, ok := ncResults[1].(*telego.InlineQueryResultArticle)
	if !ok || handArt.Title != "Suas cartas (toque para estado do jogo):" {
		t.Fatalf("expected 'Suas cartas (toque para estado do jogo):' article, got %+v", ncResults[1])
	}
}

func TestInlineHandler_DrawTwoStackingDisplay(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	// Find or draw a DrawTwo card for current player
	var p2 uno.PlayerID
	for i := 0; i < 50; i++ {
		pub, _ := svc.PublicView(ctx, gameID)
		if pub.Phase != uno.TakingTurn {
			break
		}
		curr := pub.CurrentTurn
		pv, _ := svc.PlayerView(ctx, game.Actor{PlayerID: curr}, gameID)
		var d2CardID uno.CardID
		var otherPlayableID uno.CardID
		for _, c := range pv.Hand {
			if c.Playable {
				if c.Card.Rank == uno.DrawTwo {
					d2CardID = c.Card.ID
					break
				} else if otherPlayableID == "" && c.Card.Rank < uno.Wild {
					otherPlayableID = c.Card.ID
				}
			}
		}
		if d2CardID != "" {
			res, err := svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   d2CardID,
				Revision: pub.Revision,
			})
			if err == nil && res.View.DrawCounter > 0 {
				p2 = res.View.CurrentTurn
				break
			}
		} else if otherPlayableID != "" {
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   otherPlayableID,
				Revision: pub.Revision,
			})
		} else {
			if pv.DrawnCardID == "" {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.DrawCard,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			} else {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.PassTurn,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			}
		}
	}

	if p2 == 0 {
		t.Skip("Could not play DrawTwo within turn limit")
	}

	pub, _ := svc.PublicView(ctx, gameID)
	if pub.DrawCounter != 2 {
		t.Fatalf("expected DrawCounter 2, got %d", pub.DrawCounter)
	}

	// P2 opens inline query
	inlineHandler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q_p2_draw2",
		From:  telego.User{LanguageCode: "pt-br", ID: int64(p2), FirstName: "P2"},
		Query: "g_" + string(gameID),
	})

	results := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1].Results
	var drawSticker *telego.InlineQueryResultCachedSticker
	for _, r := range results {
		if st, ok := r.(*telego.InlineQueryResultCachedSticker); ok && st.StickerFileID == Stickers["option_draw"] {
			drawSticker = st
			break
		}
	}

	if drawSticker == nil {
		t.Fatalf("expected draw option sticker")
	}
	txtContent, ok := drawSticker.InputMessageContent.(*telego.InputTextMessageContent)
	if !ok || txtContent.MessageText != "Comprando 2 cartas" {
		t.Fatalf("expected 'Comprando 2 cartas', got %+v", drawSticker.InputMessageContent)
	}

	// Verify non-DrawTwo cards are not playable
	p2View, _ := svc.PlayerView(ctx, game.Actor{PlayerID: p2}, gameID)
	for _, c := range p2View.Hand {
		if c.Card.Rank != uno.DrawTwo && c.Playable {
			t.Errorf("card %v should not be playable when DrawCounter > 0", c.Card)
		}
	}
}

func TestInlineHandler_UnoAnnouncedNoReaction(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	renderer.SetBotID(999)
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	unoAnnouncedTriggered := false
	for step := 0; step < 120; step++ {
		pub, err := svc.PublicView(ctx, gameID)
		if err != nil || pub.Closed {
			break
		}
		if pub.Phase == uno.ChoosingColor {
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: pub.ColorChooserID, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.ChooseColor,
				PlayerID: pub.ColorChooserID,
				Color:    uno.Red,
				Revision: pub.Revision,
			})
			continue
		}
		curr := pub.CurrentTurn
		pv, _ := svc.PlayerView(ctx, game.Actor{PlayerID: curr}, gameID)
		var playCardID uno.CardID
		for _, c := range pv.Hand {
			if c.Playable {
				playCardID = c.Card.ID
				break
			}
		}
		if playCardID != "" {
			if len(pv.Hand) == 2 {
				tok, _ := tokens.CreateActionToken(curr, gameID, -1001, uno.Action{
					Type:     uno.PlayCard,
					PlayerID: curr,
					CardID:   playCardID,
					Revision: pub.Revision,
				}, time.Minute)

				inlineHandler.HandleChosenInlineResult(ctx, &telego.ChosenInlineResult{
					ResultID: tok,
					From:     telego.User{LanguageCode: "pt-br", ID: int64(curr), FirstName: "UnoPlayer"},
				})

				waitForCondition(t, "UNO announcement", func() bool {
					mockAPI.mu.Lock()
					defer mockAPI.mu.Unlock()
					for _, msg := range mockAPI.SentMessages {
						if strings.Contains(msg.Text, "UNO!!!") {
							return true
						}
					}
					return false
				})

				// The UNO shout is a plain message: no reaction is sent, so
				// the announcement burst stays as small as possible.
				if reactions := mockAPI.GetSentReactions(); len(reactions) != 0 {
					t.Fatalf("expected no SetMessageReaction on UNO announcement, got %d", len(reactions))
				}
				after, err := svc.PublicView(ctx, gameID)
				if err != nil {
					t.Fatal(err)
				}
				expectedTarget := int64(999)
				if after.CurrentTurn == curr {
					expectedTarget = int64(curr)
				}
				mockAPI.mu.Lock()
				messages := append([]telego.SendMessageParams(nil), mockAPI.SentMessages...)
				mockAPI.mu.Unlock()
				found := false
				for _, msg := range messages {
					if strings.Contains(msg.Text, "UNO!!!") && strings.Contains(msg.Text, "UMA") {
						found = true
						if !strings.Contains(msg.Text, fmt.Sprintf(`href="tg://user?id=%d"`, expectedTarget)) {
							t.Fatalf("UNO used previous turn identity: %s", msg.Text)
						}
					}
				}
				if !found {
					t.Fatal("missing UNO announcement")
				}
				unoAnnouncedTriggered = true
				break
			}
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   playCardID,
				Revision: pub.Revision,
			})
		} else {
			if pv.DrawnCardID == "" {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.DrawCard,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			} else {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.PassTurn,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			}
		}
	}

	if !unoAnnouncedTriggered {
		t.Skip("Could not reach 2-to-1 card state within step limit")
	}
}

func TestInlineHandler_DynamicRevisionQuery(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(100, 10, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	handler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 10, ChatID: -1001}, game.CreateRequest{ChatName: "Test Chat", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 10, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 10})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 20, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 20})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 10, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 10, DealerID: 10})

	pub, _ := svc.PublicView(ctx, gameID)

	// Send inline query formatted with revision: g_<gameID>_<revision>
	queryWithRev := fmt.Sprintf("g_%s_%d", gameID, pub.Revision)
	handler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "query_rev_1",
		From:  telego.User{LanguageCode: "pt-br", ID: int64(pub.CurrentTurn), FirstName: "Active"},
		Query: queryWithRev,
	})

	if len(mockAPI.AnsweredInlines) != 1 {
		t.Fatalf("expected 1 answered inline query, got %d", len(mockAPI.AnsweredInlines))
	}
	ans := mockAPI.AnsweredInlines[0]
	if len(ans.Results) == 0 {
		t.Fatal("expected non-empty results for dynamic revision query")
	}
}

func TestSortHand(t *testing.T) {
	hand := []game.CardView{
		{Card: uno.Card{ID: "w", Rank: uno.Wild}},
		{Card: uno.Card{ID: "y1", Color: uno.Yellow, Rank: uno.One}},
		{Card: uno.Card{ID: "r2", Color: uno.Red, Rank: uno.Two}},
		{Card: uno.Card{ID: "b3", Color: uno.Blue, Rank: uno.Three}},
		{Card: uno.Card{ID: "g4", Color: uno.Green, Rank: uno.Four}},
		{Card: uno.Card{ID: "r1", Color: uno.Red, Rank: uno.One}},
		{Card: uno.Card{ID: "w4", Rank: uno.WildDrawFour}},
	}
	sorted := sortHand(hand)

	expectedIDs := []string{"r1", "r2", "b3", "g4", "y1", "w", "w4"}
	for i, c := range sorted {
		if string(c.Card.ID) != expectedIDs[i] {
			t.Fatalf("at index %d: expected %s, got %s", i, expectedIDs[i], c.Card.ID)
		}
	}
}

func TestInlineHandler_CallBluffSticker(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(100, 10, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	handler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Bluff Chat", Rules: uno.BotRules()})
	gameID := out.View.GameID
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	_, _ = svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	var victim uno.PlayerID
	for step := 0; step < 120; step++ {
		pub, err := svc.PublicView(ctx, gameID)
		if err != nil || pub.Closed {
			break
		}
		if pub.Phase == uno.ChoosingColor {
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: pub.ColorChooserID, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.ChooseColor,
				PlayerID: pub.ColorChooserID,
				Color:    uno.Blue,
				Revision: pub.Revision,
			})
			afterPub, _ := svc.PublicView(ctx, gameID)
			if afterPub.TopCard != nil && afterPub.TopCard.Rank == uno.WildDrawFour && afterPub.CanCallBluff {
				victim = afterPub.CurrentTurn
				break
			}
			continue
		}
		curr := pub.CurrentTurn
		pv, _ := svc.PlayerView(ctx, game.Actor{PlayerID: curr}, gameID)
		var wildFourID, anyPlayable uno.CardID
		for _, c := range pv.Hand {
			if c.Card.Rank == uno.WildDrawFour && c.Playable {
				wildFourID = c.Card.ID
				break
			}
			if c.Playable && anyPlayable == "" {
				anyPlayable = c.Card.ID
			}
		}
		if wildFourID != "" && len(pv.Hand) > 1 {
			_, err = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   wildFourID,
				Revision: pub.Revision,
			})
			if err == nil {
				continue
			}
		}
		if anyPlayable != "" {
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
				Type:     uno.PlayCard,
				PlayerID: curr,
				CardID:   anyPlayable,
				Revision: pub.Revision,
			})
		} else {
			if pv.DrawnCardID == "" {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.DrawCard,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			} else {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: curr, ChatID: -1001}, gameID, uno.Action{
					Type:     uno.PassTurn,
					PlayerID: curr,
					Revision: pub.Revision,
				})
			}
		}
	}

	if victim == 0 {
		t.Skip("Could not reach +4 wild play within step limit")
	}

	// Victim opens inline query
	handler.HandleInlineQuery(ctx, &telego.InlineQuery{
		ID:    "q_victim_bluff",
		From:  telego.User{LanguageCode: "pt-br", ID: int64(victim), FirstName: "Victim"},
		Query: "g_" + string(gameID),
	})

	results := mockAPI.AnsweredInlines[len(mockAPI.AnsweredInlines)-1].Results
	var bluffSticker *telego.InlineQueryResultCachedSticker
	for _, r := range results {
		if st, ok := r.(*telego.InlineQueryResultCachedSticker); ok && st.StickerFileID == Stickers["option_bluff"] {
			bluffSticker = st
			break
		}
	}
	if bluffSticker == nil {
		t.Fatal("expected option_bluff sticker in results when CanCallBluff is true")
	}
}

func TestInlineHandler_ChosenResultReleasedWhenQueueSaturated(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	inlineHandler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher, nil)
	ctx := context.Background()

	chatID := game.ChatID(-100888)
	actorID := uno.PlayerID(42)

	// Block the worker queue for chatID
	blocker := make(chan struct{})
	started := make(chan struct{})
	dispatcher.EnqueueChat(chatID, func(ctx context.Context) {
		close(started)
		<-blocker
	})
	waitDispatchSignal(t, started)

	// Fill the buffer to saturation
	for i := 0; i < ChatQueueCapacity; i++ {
		dispatcher.EnqueueChat(chatID, func(ctx context.Context) {})
	}

	// Create an action token
	tok, err := tokens.CreateActionToken(actorID, "game1", chatID, uno.Action{
		Type:     uno.PlayCard,
		PlayerID: actorID,
		CardID:   "c01",
		Revision: 1,
	}, time.Minute)
	if err != nil {
		t.Fatalf("failed to create action token: %v", err)
	}

	// Chosen inline result should fail to enqueue and release the token
	accepted := inlineHandler.HandleChosenInlineResult(ctx, &telego.ChosenInlineResult{
		ResultID: tok,
		From:     telego.User{LanguageCode: "pt-br", ID: int64(actorID), FirstName: "Player42"},
	})
	close(blocker)

	if accepted {
		t.Errorf("expected HandleChosenInlineResult to return false on saturated queue")
	}

	// The token must have been released, so consuming it again should succeed
	_, status := tokens.ConsumeAction(tok, actorID)
	if status != ConsumeOK {
		t.Fatalf("expected token to be released and consumeable, got status %v", status)
	}
}

func TestRejectedPlayPostsOnlyTheGameState(t *testing.T) {
	ctx := context.Background()
	api := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	renderer.userCache.Put(1, "Alice", "")
	renderer.userCache.Put(2, "Bob", "")
	tokens := NewTokenStore(100, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)
	inlineHandler := NewInlineHandler(api, svc, renderer, tokens, time.Minute, dispatcher, nil)

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.CaseiroRules()})
	gameID := out.View.GameID
	svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	started, _ := svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	// Give the non-current player a token for a play they cannot make.
	other := uno.PlayerID(1)
	if started.View.CurrentTurn == 1 {
		other = 2
	}
	token, err := tokens.CreateActionToken(other, gameID, -1001, uno.Action{
		Type: uno.PlayCard, PlayerID: other, CardID: "c001", Revision: started.View.Revision,
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	inlineHandler.HandleChosenInlineResult(ctx, &telego.ChosenInlineResult{
		ResultID: token,
		From:     telego.User{LanguageCode: "pt-br", ID: int64(other), FirstName: "Other"},
	})
	waitForCondition(t, "rejection state message", func() bool {
		return strings.Contains(api.LastSentMessage(), "🃏 Topo:")
	})

	msg := api.LastSentMessage()
	t.Logf("rejection message:\n%s", msg)
	if strings.Contains(msg, "não aceita") || strings.Contains(msg, "não é a vez") {
		t.Fatalf("rejection still exposes an error lecture: %s", msg)
	}
	// It must be the same projection as /state, not just the turn line.
	for _, want := range []string{"🃏 Topo:", "\n\nVez de:", "\n👥 ", "(7) →"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("rejection missing %q: %s", want, msg)
		}
	}
}

func TestGreyStickerPostsTheGameState(t *testing.T) {
	ctx := context.Background()
	api := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	renderer.userCache.Put(1, "Alice", "")
	renderer.userCache.Put(2, "Bob", "")
	tokens := NewTokenStore(100, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)
	h := NewInlineHandler(api, svc, renderer, tokens, time.Minute, dispatcher, nil)

	out, _ := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.CaseiroRules()})
	gameID := out.View.GameID
	svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
	svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: -1001}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
	svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: -1001}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})

	// A player who is not in turn still gets grey cards in their hand menu.
	other := uno.PlayerID(1)
	view, _ := svc.PublicView(ctx, gameID)
	if view.CurrentTurn == 1 {
		other = 2
	}
	results, _ := h.buildPlayerHandResults(ctx, i18n.PT, other, gameID, "")
	var grey *telego.InlineQueryResultCachedSticker
	for _, result := range results {
		if s, ok := result.(*telego.InlineQueryResultCachedSticker); ok && strings.HasPrefix(s.ID, "grey_") {
			grey = s
			break
		}
	}
	if grey == nil {
		t.Fatal("no grey sticker for the idle player")
	}
	if grey.InputMessageContent == nil {
		t.Fatal("grey sticker has no message content")
	}
	text := grey.InputMessageContent.(*telego.InputTextMessageContent).MessageText
	t.Logf("grey sticker message:\n%s", text)
	if strings.Contains(text, "não pode ser jogada") || strings.Contains(text, "Abra suas cartas") {
		t.Fatalf("grey sticker still posts an error lecture: %s", text)
	}
	for _, want := range []string{"🃏 Topo:", "\n\nVez de:", "\n👥 ", "(7) →"} {
		if !strings.Contains(text, want) {
			t.Fatalf("grey sticker missing %q: %s", want, text)
		}
	}
}

func TestInlineHandShowsPassControlAfterDraw(t *testing.T) {
	ctx := context.Background()
	api := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)
	h := NewInlineHandler(api, svc, renderer, tokens, time.Minute, dispatcher, nil)

	// Drawing never passes the turn on its own, so after a voluntary draw
	// the hand must always offer the manual pass control — whether or not
	// the drawn card is playable — and no longer offer drawing again.
	for attempt := 0; attempt < 50; attempt++ {
		chatID := game.ChatID(-2001 - int64(attempt))
		out, err := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: chatID}, game.CreateRequest{ChatName: "Group UNO", Rules: uno.BotRules()})
		if err != nil {
			t.Fatal(err)
		}
		gameID := out.View.GameID
		svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: chatID}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
		svc.Apply(ctx, game.Actor{PlayerID: 2, ChatID: chatID}, gameID, uno.Action{Type: uno.JoinGame, PlayerID: 2, Revision: 1})
		startOut, err := svc.Apply(ctx, game.Actor{PlayerID: 1, ChatID: chatID}, gameID, uno.Action{Type: uno.StartGame, PlayerID: 1, Revision: 2})
		if err != nil {
			t.Fatal(err)
		}
		view := startOut.View
		if view.Phase != uno.TakingTurn || view.DrawCounter > 0 {
			continue // opening card effect; try a fresh game
		}
		actor := view.CurrentTurn
		drawOut, err := svc.Apply(ctx, game.Actor{PlayerID: actor, ChatID: chatID}, gameID, uno.Action{
			Type: uno.DrawCard, PlayerID: actor, Revision: view.Revision,
		})
		if err != nil {
			t.Fatal(err)
		}
		if drawOut.View.CurrentTurn != actor {
			t.Fatalf("voluntary draw passed the turn to %d", drawOut.View.CurrentTurn)
		}
		results, _ := h.buildPlayerHandResults(ctx, i18n.PT, actor, gameID, "")
		var passToken string
		for _, result := range results {
			sticker, ok := result.(*telego.InlineQueryResultCachedSticker)
			if !ok {
				continue
			}
			switch sticker.StickerFileID {
			case Stickers["option_pass"]:
				passToken = sticker.ID
			case Stickers["option_draw"]:
				t.Fatal("hand still offers drawing after a voluntary draw")
			}
		}
		if passToken == "" {
			t.Fatal("hand has no pass control after drawing")
		}
		tok, status := tokens.ConsumeAction(passToken, actor)
		if status != ConsumeOK || tok.Action.Type != uno.PassTurn {
			t.Fatalf("pass control token = %+v status %v", tok.Action, status)
		}
		return
	}
	t.Fatal("never got a plain taking-turn opening")
}

func TestInlineHandler_LogsQueryTrail(t *testing.T) {
	var buf bytes.Buffer
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	dispatcher := NewDispatcher(nil, nil)
	defer dispatcher.Stop(2 * time.Second)

	handler := NewInlineHandler(mockAPI, svc, renderer, tokens, time.Minute, dispatcher,
		slog.New(slog.NewTextHandler(&buf, nil)))
	handler.HandleInlineQuery(context.Background(), &telego.InlineQuery{
		ID:   "q_log_1",
		From: telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Alice"},
	})

	logs := buf.String()
	for _, want := range []string{
		"inline query received", "query_id=q_log_1", "game_found=false",
		"inline query answered", "results=1", "fallback=false", "duration_ms=",
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("missing %q in logs: %s", want, logs)
		}
	}
}
