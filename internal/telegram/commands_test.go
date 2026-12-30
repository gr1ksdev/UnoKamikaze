package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

func TestCommandHandler_NovoEntrarIniciarCancelar(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)

	ctx := context.Background()
	chatID := int64(-100100)

	// 1. /newgame by Alice (ID 1)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Alice", Username: "alice"},
		Text: "/newgame@unokamikaze",
	})

	lastMsg := mockAPI.LastSentMessage()
	// The lobby names no players and shows no owner.
	if !strings.Contains(lastMsg, "Lobby iniciado!") || strings.Contains(lastMsg, "Alice") {
		t.Fatalf("expected lobby message, got: %s", lastMsg)
	}

	// Verify Alice is owner but observer (0 players in lobby)
	summary, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatalf("expected game to exist: %v", err)
	}
	view, _ := svc.PublicView(ctx, summary.GameID)
	if view.OwnerID != 1 {
		t.Errorf("expected Alice (1) to be owner, got %d", view.OwnerID)
	}
	if len(view.Players) != 0 {
		t.Errorf("expected 0 players in lobby, got %d", len(view.Players))
	}

	// 2. /join by Bob (ID 2)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		MessageID: 42,
		Chat:      telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Bob", Username: "bob"},
		Text:      "/join@unokamikaze",
	})
	// Confirmation only, in reply to the /join command: the lobby message
	// from /newgame is not resent.
	confirmation := mockAPI.SentMessages[len(mockAPI.SentMessages)-1]
	if confirmation.Text != "Você entrou na partida" || confirmation.ReplyParameters == nil || confirmation.ReplyParameters.MessageID != 42 {
		t.Fatalf("expected join confirmation in reply to the command, got: %+v", confirmation)
	}
	lobbyCount := 0
	for _, sent := range mockAPI.SentMessages {
		if strings.Contains(sent.Text, "Lobby iniciado!") {
			lobbyCount++
		}
	}
	if lobbyCount != 1 {
		t.Fatalf("expected lobby message exactly once (from /newgame), got %d", lobbyCount)
	}

	// 3. /kill attempted by Bob (ID 2) -> should be forbidden because Alice (1) is owner!
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Bob", Username: "bob"},
		Text: "/kill@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Apenas o responsável") {
		t.Fatalf("expected forbidden error for non-owner cancel, got: %s", lastMsg)
	}

	// 4. /start attempted by Bob with only 1 player -> should fail (not enough players, not forbidden!)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Bob", Username: "bob"},
		Text: "/start@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "pelo menos 2 jogadores") {
		t.Fatalf("expected not enough players error, got: %s", lastMsg)
	}

	// 5. /join by Carol (ID 3)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Carol", Username: "carol"},
		Text: "/join@unokamikaze",
	})

	// 6. /start by Carol (ID 3) — any player can start once lobby has >= 2 players!
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Carol", Username: "carol"},
		Text: "/start@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Partida iniciada") {
		t.Fatalf("expected game started message, got: %s", lastMsg)
	}
	if len(mockAPI.SentStickers) == 0 {
		t.Fatalf("expected initial top card sticker to be sent on /start")
	}

	// Verify reply markup on the started message has only "🃏 Suas cartas" button (no "Atualizar estado")
	lastSentParams := mockAPI.SentMessages[len(mockAPI.SentMessages)-1]
	markup, ok := lastSentParams.ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if !ok || markup == nil || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
		t.Fatalf("expected exactly 1 button in game keyboard, got: %#v", lastSentParams.ReplyMarkup)
	}
	if markup.InlineKeyboard[0][0].Text != "🃏 Suas cartas" {
		t.Fatalf("expected '🃏 Suas cartas' button text, got: %s", markup.InlineKeyboard[0][0].Text)
	}

	// Verify game is playing with numbered start (Rank < Skip) and both have 7 cards
	view2, _ := svc.PublicView(ctx, summary.GameID)
	if view2.Phase != uno.TakingTurn {
		t.Fatalf("expected TakingTurn phase, got %v", view2.Phase)
	}
	if view2.TopCard.Rank >= uno.Skip {
		t.Fatalf("expected numbered top card (< Skip), got %v", view2.TopCard.Rank)
	}
	for _, p := range view2.Players {
		if p.CardCount != 7 {
			t.Fatalf("expected player %d to have 7 cards, got %d", p.ID, p.CardCount)
		}
	}

	// 7. /state
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Bob", Username: "bob"},
		Text: "/state@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "🃏 Topo:") {
		t.Fatalf("expected state message, got: %s", lastMsg)
	}

	// 8. /kill by Alice (owner)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Fun"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Alice", Username: "alice"},
		Text: "/kill@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Partida cancelada pelo responsável") {
		t.Fatalf("expected cancel message, got: %s", lastMsg)
	}

	// Verify game is closed
	viewAfter, err := svc.PublicView(ctx, summary.GameID)
	if err != nil {
		t.Fatalf("unexpected error getting public view: %v", err)
	}
	if !viewAfter.Closed {
		t.Errorf("expected game to be closed")
	}

	// Verify chat no longer has an active game
	_, errChat := svc.FindChatGame(ctx, game.ChatID(chatID))
	if !errors.Is(errChat, game.ErrNoActiveGame) {
		t.Errorf("expected ErrNoActiveGame, got %v", errChat)
	}
}

func TestCommandHandler_FiltersAndAliases(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)
	ctx := context.Background()

	// 1. Command addressed to another bot: /newgame@otherbot -> ignored!
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: -1001, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "User"},
		Text: "/newgame@otherbot",
	})
	if len(mockAPI.SentMessages) != 0 {
		t.Fatalf("expected no response to command addressed to other bot")
	}

	// 2. Command from a bot: ignored!
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: -1001, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "BotUser", IsBot: true},
		Text: "/newgame@unokamikaze",
	})
	if len(mockAPI.SentMessages) != 0 {
		t.Fatalf("expected no response to bot sender")
	}

	// 3. Command as channel / sender chat -> rejected
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat:       telego.Chat{ID: -1001, Type: "supergroup"},
		From:       &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "User"},
		SenderChat: &telego.Chat{ID: -10099, Type: "channel"},
		Text:       "/newgame@unokamikaze",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "não como canal") {
		t.Fatalf("expected sender chat warning, got: %s", mockAPI.LastSentMessage())
	}

	// 4. Forum topic message -> rejected
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat:            telego.Chat{ID: -1001, Type: "supergroup"},
		From:            &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "User"},
		IsTopicMessage:  true,
		MessageThreadID: 42,
		Text:            "/newgame@unokamikaze",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Tópicos de fórum ainda não são suportados") {
		t.Fatalf("expected forum topic warning, got: %s", mockAPI.LastSentMessage())
	}

	// 5. Private chat /help vs /newgame
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: 100, Type: "private"},
		From: &telego.User{ID: 100, FirstName: "User", LanguageCode: "pt-br"},
		Text: "/newgame@unokamikaze",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Este comando só pode ser utilizado em grupos") {
		t.Fatalf("expected private chat group warning, got: %s", mockAPI.LastSentMessage())
	}

	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: 100, Type: "private"},
		From: &telego.User{ID: 100, FirstName: "User", LanguageCode: "pt-br"},
		Text: "/help@unokamikaze",
	})
	if len(mockAPI.SentRichMessages) == 0 ||
		!strings.Contains(mockAPI.SentRichMessages[len(mockAPI.SentRichMessages)-1].RichMessage.HTML, "Ajuda") {
		t.Fatalf("expected rich help in private chat, got: %+v", mockAPI.SentRichMessages)
	}

	// 6. /kill alias in group
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: -1002, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "User"},
		Text: "/newgame@unokamikaze",
	})
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: -1002, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "User"},
		Text: "/kill@unokamikaze",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Partida cancelada") {
		t.Fatalf("expected /kill to act as cancel alias, got: %s", mockAPI.LastSentMessage())
	}

	// 7. Case-insensitive bot username command: /newgame@UNOKAMIKAZE works with unokamikaze
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: -1003, Type: "supergroup", Title: "Test Group"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Creator"},
		Text: "/newgame@UNOKAMIKAZE",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Lobby iniciado!") {
		t.Fatalf("expected /newgame@UNOKAMIKAZE to work, got: %s", mockAPI.LastSentMessage())
	}
	// Verify creator is NOT auto-enrolled (0 players in lobby)
	gSummary, err := svc.FindChatGame(ctx, game.ChatID(-1003))
	if err != nil {
		t.Fatalf("expected game created at -1003: %v", err)
	}
	gView, _ := svc.PublicView(ctx, gSummary.GameID)
	if len(gView.Players) != 0 {
		t.Fatalf("expected 0 players in lobby, got %d", len(gView.Players))
	}
}

func TestCommandHandler_PrivateStartAndHelp(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	handler := NewCommandHandler(mockAPI, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "DynamicBot_42", nil)
	private := telego.Chat{ID: 100, Type: "private"}
	user := &telego.User{ID: 100, FirstName: "User", LanguageCode: "pt-br"}

	handler.HandleMessage(t.Context(), &telego.Message{Chat: private, From: user, Text: "/start"})
	if len(mockAPI.SentRichMessages) != 1 {
		t.Fatalf("expected one rich welcome message, got %d", len(mockAPI.SentRichMessages))
	}
	welcome := mockAPI.SentRichMessages[0].RichMessage.HTML
	for _, expected := range []string{
		"tg://photo?id=thumb",
		"Bem-vindo ao Uno!",
		"/newgame",
		"/join",
		"/start",
	} {
		if !strings.Contains(welcome, expected) {
			t.Fatalf("welcome is missing %q: %s", expected, welcome)
		}
	}
	for _, forbidden := range []string{"V2", "Golang", "desenvolvida em Go", "bot Python", "Kamikaze"} {
		if strings.Contains(welcome, forbidden) {
			t.Fatalf("welcome exposed %q: %s", forbidden, welcome)
		}
	}
	markup, ok := mockAPI.SentRichMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if !ok || markup == nil || len(markup.InlineKeyboard) != 3 {
		t.Fatalf("welcome buttons missing: %+v", mockAPI.SentRichMessages[0].ReplyMarkup)
	}
	if !strings.Contains(markup.InlineKeyboard[0][0].URL, "dynamicbot_42?startgroup=true") {
		t.Fatalf("add-to-group button wrong: %+v", markup.InlineKeyboard[0][0])
	}

	handler.HandleMessage(t.Context(), &telego.Message{Chat: private, From: user, Text: "/help"})
	if len(mockAPI.SentRichMessages) != 2 || len(mockAPI.SentMessages) != 0 {
		t.Fatalf("expected rich help message, rich=%d text=%d", len(mockAPI.SentRichMessages), len(mockAPI.SentMessages))
	}
	help := mockAPI.SentRichMessages[1].RichMessage.HTML
	for _, expected := range []string{"Ajuda", "Comandos", "/newgame", "/x1new", "/importranking", "<details>", "dynamicbot_42"} {
		if !strings.Contains(help, expected) {
			t.Fatalf("help is missing %q: %s", expected, help)
		}
	}
}

func TestCommandHandler_StartGroupDeepLinkDoesNotStartGame(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	handler := NewCommandHandler(mockAPI, svc, NewRenderer(nil), NewTokenStore(100, 10, time.Now, nil), "dynamicbot_42", nil)
	chat := telego.Chat{ID: -10042, Type: "supergroup", Title: "New Group"}

	handler.HandleMessage(t.Context(), &telego.Message{
		Chat: chat,
		From: &telego.User{LanguageCode: "pt-br", ID: 42, FirstName: "User"},
		Text: "/start@DynamicBot_42 true",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Uno adicionado") || !strings.Contains(mockAPI.LastSentMessage(), "/newgame") {
		t.Fatalf("unexpected startgroup response: %s", mockAPI.LastSentMessage())
	}
	if _, err := svc.FindChatGame(t.Context(), game.ChatID(chat.ID)); !errors.Is(err, game.ErrNoActiveGame) {
		t.Fatalf("startgroup payload created or started a game: %v", err)
	}
}

func TestCommandHandler_ReplyMarkup_OmitsNull(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)

	ctx := context.Background()
	// Trigger a message without markup (e.g., /help)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: 100, Type: "private"},
		From: &telego.User{ID: 100, FirstName: "User", LanguageCode: "pt-br"},
		Text: "/help@unokamikaze",
	})

	if len(mockAPI.SentRichMessages) == 0 {
		t.Fatalf("expected a rich message to be sent")
	}

	lastParams := mockAPI.SentRichMessages[len(mockAPI.SentRichMessages)-1]
	if lastParams.ReplyMarkup != nil {
		t.Errorf("expected ReplyMarkup to be nil, got: %#v", lastParams.ReplyMarkup)
	}

	data, err := json.Marshal(lastParams)
	if err != nil {
		t.Fatalf("failed to marshal params to JSON: %v", err)
	}

	if strings.Contains(string(data), "reply_markup") {
		t.Errorf("expected JSON to omit reply_markup, but got: %s", string(data))
	}
}

func TestCommandHandler_ResetByOwnerInvalidatesStateAndTokens(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	tokens := NewTokenStore(100, 10, time.Now, nil)
	handler := NewCommandHandler(mockAPI, svc, NewRenderer(NewUserCache(100)), tokens, "unokamikaze", nil)
	ctx := context.Background()
	chatID := int64(-2001)
	owner := int64(10)

	handler.HandleMessage(ctx, &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "Reset"}, From: &telego.User{LanguageCode: "pt-br", ID: owner}, Text: "/newgame@unokamikaze"})
	summary, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatal(err)
	}
	token, err := tokens.CreateActionToken(uno.PlayerID(owner), summary.GameID, game.ChatID(chatID), uno.Action{PlayerID: uno.PlayerID(owner)}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler.HandleMessage(ctx, &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: owner}, Text: "/reset@UNOKAMIKAZE"})
	if !strings.Contains(mockAPI.LastSentMessage(), "Estado deste grupo resetado") {
		t.Fatalf("unexpected reset reply: %s", mockAPI.LastSentMessage())
	}
	if _, err := svc.FindChatGame(ctx, game.ChatID(chatID)); !errors.Is(err, game.ErrNoActiveGame) {
		t.Fatalf("game survived reset: %v", err)
	}
	if _, status := tokens.ConsumeAction(token, uno.PlayerID(owner)); status != ConsumeNotFound {
		t.Fatalf("old token survived reset: %v", status)
	}
	handler.HandleMessage(ctx, &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "Reset"}, From: &telego.User{LanguageCode: "pt-br", ID: owner}, Text: "/newgame@unokamikaze"})
	if _, err := svc.FindChatGame(ctx, game.ChatID(chatID)); err != nil {
		t.Fatalf("new game failed after reset: %v", err)
	}
}

func TestCommandHandler_ResetByAdminAndRejectMember(t *testing.T) {
	for _, test := range []struct {
		name    string
		member  telego.ChatMember
		allowed bool
	}{
		{"creator", &telego.ChatMemberOwner{Status: telego.MemberStatusCreator}, true},
		{"administrator", &telego.ChatMemberAdministrator{Status: telego.MemberStatusAdministrator}, true},
		{"member", &telego.ChatMemberMember{Status: telego.MemberStatusMember}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			mockAPI := newMockBotAPI()
			mockAPI.ChatMembers[20] = test.member
			svc, _ := game.NewService()
			handler := NewCommandHandler(mockAPI, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
			ctx := context.Background()
			chatID := int64(-2100)
			handler.HandleMessage(ctx, &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 10}, Text: "/newgame@unokamikaze"})
			handler.HandleMessage(ctx, &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 20}, Text: "/reset@unokamikaze"})
			_, err := svc.FindChatGame(ctx, game.ChatID(chatID))
			if test.allowed && !errors.Is(err, game.ErrNoActiveGame) {
				t.Fatalf("authorized reset left game: %v", err)
			}
			if !test.allowed && err != nil {
				t.Fatalf("denied reset changed game: %v", err)
			}
			if !test.allowed && !strings.Contains(mockAPI.LastSentMessage(), "Apenas o responsável") {
				t.Fatalf("unexpected denial: %s", mockAPI.LastSentMessage())
			}
		})
	}
}

func TestCommandHandler_AdminResetWithoutGameAndRoleFailure(t *testing.T) {
	mockAPI := newMockBotAPI()
	mockAPI.ChatMembers[20] = &telego.ChatMemberAdministrator{Status: telego.MemberStatusAdministrator}
	svc, _ := game.NewService()
	handler := NewCommandHandler(mockAPI, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
	msg := &telego.Message{Chat: telego.Chat{ID: -2200, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 20}, Text: "/reset@unokamikaze"}
	handler.HandleMessage(context.Background(), msg)
	if !strings.Contains(mockAPI.LastSentMessage(), "fila deste grupo foi renovada") {
		t.Fatalf("unexpected empty reset reply: %s", mockAPI.LastSentMessage())
	}

	mockAPI.ChatMemberErr = errors.New("telegram unavailable")
	msg.Chat.ID = -2201
	handler.HandleMessage(context.Background(), msg)
	if !strings.Contains(mockAPI.LastSentMessage(), "confirmar sua permissão") {
		t.Fatalf("unexpected role failure reply: %s", mockAPI.LastSentMessage())
	}
}

func TestCommandHandler_ResetRejectsUnsupportedSendersAndChats(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, _ := game.NewService()
	handler := NewCommandHandler(mockAPI, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
	ctx := context.Background()

	handler.HandleReset(ctx, &telego.Message{
		Chat: telego.Chat{ID: -2300, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 1},
		SenderChat: &telego.Chat{ID: -2300, Type: "supergroup"}, Text: "/reset@unokamikaze",
	}, nil)
	if !strings.Contains(mockAPI.LastSentMessage(), "administrador identificável") {
		t.Fatalf("anonymous reset was not rejected: %s", mockAPI.LastSentMessage())
	}
	handler.HandleReset(ctx, &telego.Message{
		Chat: telego.Chat{ID: -2300, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 1},
		IsTopicMessage: true, MessageThreadID: 7, Text: "/reset@unokamikaze",
	}, nil)
	if !strings.Contains(mockAPI.LastSentMessage(), "chat geral") {
		t.Fatalf("topic reset was not rejected: %s", mockAPI.LastSentMessage())
	}
	handler.HandleReset(ctx, &telego.Message{
		Chat: telego.Chat{ID: 1, Type: "private"}, From: &telego.User{LanguageCode: "pt-br", ID: 1}, Text: "/reset@unokamikaze",
	}, nil)
	if !strings.Contains(mockAPI.LastSentMessage(), "só pode ser utilizado em grupos") {
		t.Fatalf("private reset was not rejected: %s", mockAPI.LastSentMessage())
	}
}

func TestOrdinaryThreadsAllowCommandsAndReset(t *testing.T) {
	for _, directReset := range []bool{false, true} {
		name := "command reset"
		if directReset {
			name = "recovery reset"
		}
		t.Run(name, func(t *testing.T) {
			api := newMockBotAPI()
			svc, err := game.NewService()
			if err != nil {
				t.Fatal(err)
			}
			h := NewCommandHandler(api, svc, NewRenderer(nil), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
			msg := &telego.Message{Chat: telego.Chat{ID: -8001, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}, MessageThreadID: 42, Text: "/newgame@unokamikaze"}
			h.HandleMessage(t.Context(), msg)
			summary, err := svc.FindChatGame(t.Context(), game.ChatID(msg.Chat.ID))
			if err != nil {
				t.Fatal(err)
			}
			msg.From = &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Player"}
			msg.Text = "/join@unokamikaze"
			h.HandleMessage(t.Context(), msg)
			view, err := svc.PublicView(t.Context(), summary.GameID)
			if err != nil {
				t.Fatal(err)
			}
			if len(view.Players) != 1 || view.Players[0].ID != 2 {
				t.Fatal("ordinary thread prevented joining", view)
			}
			msg.Text = "/reset@unokamikaze"
			reset := func() {
				if directReset {
					h.HandleReset(t.Context(), msg, nil)
				} else {
					h.HandleMessage(t.Context(), msg)
				}
			}
			reset()
			if _, err := svc.FindChatGame(t.Context(), game.ChatID(msg.Chat.ID)); err != nil {
				t.Fatal("unauthorized thread reset removed game")
			}
			if !strings.Contains(api.LastSentMessage(), "Apenas o responsável") {
				t.Fatal(api.LastSentMessage())
			}
			msg.From = &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}
			reset()
			if _, err := svc.FindChatGame(t.Context(), game.ChatID(msg.Chat.ID)); !errors.Is(err, game.ErrNoActiveGame) {
				t.Fatal("authorized thread reset failed", err)
			}
		})
	}
}

func TestRealTopicsRemainBlockedRegardlessOfThreadID(t *testing.T) {
	for _, threadID := range []int{0, 42} {
		api := newMockBotAPI()
		svc, _ := game.NewService()
		h := NewCommandHandler(api, svc, NewRenderer(nil), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
		msg := &telego.Message{Chat: telego.Chat{ID: -8002, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: 1}, Text: "/newgame@unokamikaze"}
		h.HandleMessage(t.Context(), msg)
		summary, err := svc.FindChatGame(t.Context(), game.ChatID(msg.Chat.ID))
		if err != nil {
			t.Fatal(err)
		}
		before, err := svc.PublicView(t.Context(), summary.GameID)
		if err != nil {
			t.Fatal(err)
		}
		msg.IsTopicMessage = true
		msg.MessageThreadID = threadID
		for _, command := range []string{"/join", "/reset"} {
			msg.Text = command + "@unokamikaze"
			h.HandleMessage(t.Context(), msg)
			if !strings.Contains(api.LastSentMessage(), "Tópicos de fórum") {
				t.Fatal(api.LastSentMessage())
			}
		}
		h.HandleReset(t.Context(), msg, nil)
		if !strings.Contains(api.LastSentMessage(), "Tópicos de fórum") {
			t.Fatal(api.LastSentMessage())
		}
		after, err := svc.PublicView(t.Context(), summary.GameID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Revision != before.Revision {
			t.Fatal("topic command mutated game")
		}
	}
}

func TestCommandHandler_EntrarRoomLockedAndReentry(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)

	ctx := context.Background()
	chatID := int64(-100300)

	// 1. Owner creates game
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Owner"},
		Text: "/newgame@unokamikaze",
	})

	// 2. Players 1, 2, 3 join
	for _, id := range []int64{1, 2, 3} {
		cmdHandler.HandleMessage(ctx, &telego.Message{
			Chat: telego.Chat{ID: chatID, Type: "supergroup"},
			From: &telego.User{LanguageCode: "pt-br", ID: id, FirstName: fmt.Sprintf("Player%d", id)},
			Text: "/join@unokamikaze",
		})
	}

	// 3. Start game
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Owner"},
		Text: "/start@unokamikaze",
	})

	// 4. Player 3 leaves via /leave
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Player3"},
		Text: "/leave@unokamikaze",
	})

	// 5. Owner locks room via /close
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Owner"},
		Text: "/close@unokamikaze",
	})

	// 6. Player 3 tries to /join while locked -> rejected with room locked message
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Player3"},
		Text: "/join@unokamikaze",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Esta partida está trancada e não aceita novos jogadores") {
		t.Fatalf("expected room locked message, got: %s", mockAPI.LastSentMessage())
	}

	// 7. Owner unlocks room via /open
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Owner"},
		Text: "/open@unokamikaze",
	})

	// 8. Player 3 rejoins via /join -> accepted!
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Player3"},
		Text: "/join@unokamikaze",
	})
	if !strings.Contains(mockAPI.LastSentMessage(), "Você entrou na partida") {
		t.Fatalf("expected rejoin message, got: %s", mockAPI.LastSentMessage())
	}
}

func TestCommandHandler_EntrarAlreadyFinished(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)

	ctx := context.Background()
	chatID := int64(-100400)

	// Owner creates game with BotRules (Placements end policy)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Owner"},
		Text: "/newgame@unokamikaze",
	})
	for _, id := range []int64{1, 2, 3} {
		cmdHandler.HandleMessage(ctx, &telego.Message{
			Chat: telego.Chat{ID: chatID, Type: "supergroup"},
			From: &telego.User{LanguageCode: "pt-br", ID: id, FirstName: fmt.Sprintf("Player%d", id)},
			Text: "/join@unokamikaze",
		})
	}
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Owner"},
		Text: "/start@unokamikaze",
	})

	summary, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatal(err)
	}
	gameID := summary.GameID

	// Play until someone gets a placement
	var winnerID uno.PlayerID
	for steps := 0; steps < 500; steps++ {
		pubView, pErr := svc.PublicView(ctx, gameID)
		if pErr != nil || pubView.Closed {
			break
		}
		if len(pubView.Placements) > 0 {
			winnerID = pubView.Placements[0].PlayerID
			break
		}
		if pubView.ColorChooserID != 0 {
			_, _ = svc.Apply(ctx, game.Actor{PlayerID: pubView.ColorChooserID, ChatID: 0}, gameID, uno.Action{
				Type:     uno.ChooseColor,
				PlayerID: pubView.ColorChooserID,
				Color:    uno.Red,
				Revision: pubView.Revision,
			})
			continue
		}
		currID := pubView.CurrentTurn
		pView, pErr := svc.PlayerView(ctx, game.Actor{PlayerID: currID, ChatID: 0}, gameID)
		if pErr != nil {
			break
		}
		played := false
		for _, cv := range pView.Hand {
			if cv.Playable {
				_, applyErr := svc.Apply(ctx, game.Actor{PlayerID: currID, ChatID: 0}, gameID, uno.Action{
					Type:     uno.PlayCard,
					PlayerID: currID,
					CardID:   cv.Card.ID,
					Revision: pubView.Revision,
				})
				if applyErr == nil {
					played = true
					break
				}
			}
		}
		if !played {
			if pView.DrawnCardID != "" {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: currID, ChatID: 0}, gameID, uno.Action{
					Type:     uno.PassTurn,
					PlayerID: currID,
					Revision: pubView.Revision,
				})
			} else {
				_, _ = svc.Apply(ctx, game.Actor{PlayerID: currID, ChatID: 0}, gameID, uno.Action{
					Type:     uno.DrawCard,
					PlayerID: currID,
					Revision: pubView.Revision,
				})
			}
		}
	}

	if winnerID == 0 {
		t.Skip("no winner reached within 500 steps, skipping placement check")
	}

	// Winner attempts to /join again
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: int64(winnerID), FirstName: "Winner"},
		Text: "/join@unokamikaze",
	})
	lastMsg := mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Você já terminou esta partida e não pode entrar novamente") {
		t.Fatalf("expected already finished message, got: %s", lastMsg)
	}
}

func TestCancelGameByAdminAndCreator(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)
	ctx := context.Background()

	// Setup mock admin: user 50 is administrator
	mockAPI.ChatMembers[50] = &telego.ChatMemberAdministrator{
		Status: telego.MemberStatusAdministrator,
		User:   telego.User{LanguageCode: "pt-br", ID: 50, FirstName: "AdminUser"},
	}

	// Case 1: Admin can cancel game created by someone else
	chatID1 := int64(-3001)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID1, Type: "supergroup", Title: "UNO Admin Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "CreatorAlice"},
		Text: "/newgame@unokamikaze",
	})

	// Non-admin, non-creator attempts to cancel -> forbidden
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID1, Type: "supergroup", Title: "UNO Admin Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 20, FirstName: "NormalBob"},
		Text: "/kill@unokamikaze",
	})
	lastMsg := mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Apenas o responsável pela partida ou um administrador") {
		t.Fatalf("expected forbidden message for normal user, got: %s", lastMsg)
	}

	// Admin cancels via /kill
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID1, Type: "supergroup", Title: "UNO Admin Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 50, FirstName: "AdminUser"},
		Text: "/kill@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Partida cancelada por um administrador") {
		t.Fatalf("expected admin cancel message, got: %s", lastMsg)
	}

	// Case 2: Creator who left game can still cancel via /kill alias
	chatID2 := int64(-3002)
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID2, Type: "supergroup", Title: "UNO Creator Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "CreatorAlice"},
		Text: "/newgame@unokamikaze",
	})
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID2, Type: "supergroup", Title: "UNO Creator Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "CreatorAlice"},
		Text: "/join@unokamikaze",
	})
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID2, Type: "supergroup", Title: "UNO Creator Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 20, FirstName: "PlayerBob"},
		Text: "/join@unokamikaze",
	})
	// Creator leaves, transferring owner to Bob
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID2, Type: "supergroup", Title: "UNO Creator Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "CreatorAlice"},
		Text: "/leave@unokamikaze",
	})

	// Creator uses /kill -> succeeds
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID2, Type: "supergroup", Title: "UNO Creator Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "CreatorAlice"},
		Text: "/kill@unokamikaze",
	})
	lastMsg = mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Partida cancelada pelo responsável") {
		t.Fatalf("expected creator cancel message, got: %s", lastMsg)
	}
}

func TestNovoCommandReplacesUnstartedLobbyAndProtectsStartedGame(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)
	ctx := context.Background()

	chatID := int64(-4001)

	// 1. User 10 creates first lobby
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Alice"},
		Text: "/newgame@unokamikaze",
	})
	firstGame, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatalf("failed to find chat game: %v", err)
	}

	// User 20 enters
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 20, FirstName: "Bob"},
		Text: "/join@unokamikaze",
	})

	// 2. User 30 sends /newgame on unstarted lobby -> must create fresh clean lobby
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 30, FirstName: "Charlie"},
		Text: "/newgame@unokamikaze",
	})

	secondGame, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatalf("failed to find chat game after replace: %v", err)
	}
	if secondGame.GameID == firstGame.GameID {
		t.Fatalf("expected new game ID after /newgame on unstarted lobby, but got same ID %s", firstGame.GameID)
	}

	// Verify clean lobby message was sent
	lastMsg := mockAPI.LastSentMessage()
	if !strings.Contains(lastMsg, "Lobby iniciado!") || !strings.Contains(lastMsg, "pelo menos 2 jogadores") {
		t.Fatalf("expected lobby message, got: %s", lastMsg)
	}

	// 3. Players join the second game and start it
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 30, FirstName: "Charlie"},
		Text: "/join@unokamikaze",
	})
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 40, FirstName: "David"},
		Text: "/join@unokamikaze",
	})
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 30, FirstName: "Charlie"},
		Text: "/start@unokamikaze",
	})

	startedGame, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil || startedGame.Phase == uno.Lobby {
		t.Fatalf("expected game to be started, got: %+v, err: %v", startedGame, err)
	}

	// 4. User 50 sends /newgame while match is in progress -> MUST NOT REPLACE!
	cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Replace Test"},
		From: &telego.User{LanguageCode: "pt-br", ID: 50, FirstName: "Eve"},
		Text: "/newgame@unokamikaze",
	})

	blockedMsg := mockAPI.LastSentMessage()
	if !strings.Contains(blockedMsg, "Já existe uma partida iniciada em andamento") {
		t.Fatalf("expected blocked message for game in progress, got: %s", blockedMsg)
	}

	// Verify started game is completely intact
	afterGame, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil || afterGame.GameID != startedGame.GameID || afterGame.Phase == uno.Lobby {
		t.Fatalf("game in progress was corrupted: %+v", afterGame)
	}
}
