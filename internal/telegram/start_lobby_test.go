package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

// Any joined player may start the game, so a lobby whose creator never
// joined is never stuck; spectators are turned away with a clear notice.
func TestStartByJoinedPlayerAndSpectatorBarred(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cmdHandler := NewCommandHandler(mockAPI, svc, renderer, tokens, "unokamikaze", nil)
	ctx := context.Background()
	chatID := int64(-100200)
	send := func(id int64, name, text string) string {
		cmdHandler.HandleMessage(ctx, &telego.Message{
			Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "UNO Start"},
			From: &telego.User{ID: id, FirstName: name},
			Text: text,
		})
		return mockAPI.LastSentMessage()
	}

	// Ana creates the lobby but never joins; Beto and Caio join.
	send(1, "Ana", "/newgame@unokamikaze")
	send(2, "Beto", "/join@unokamikaze")
	send(3, "Caio", "/join@unokamikaze")

	// A spectator cannot start other people's game.
	msg := send(9, "Duda", "/start@unokamikaze")
	if !strings.Contains(msg, "Apenas jogadores inscritos podem iniciar a partida") || !strings.Contains(msg, "/join") {
		t.Fatalf("expected spectator notice, got: %s", msg)
	}
	summary, err := svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil || summary.Phase != uno.Lobby {
		t.Fatalf("spectator start must not start the game: %+v, err: %v", summary, err)
	}

	// A joined non-owner starts it.
	msg = send(3, "Caio", "/start@unokamikaze")
	if !strings.Contains(msg, "Partida iniciada") {
		t.Fatalf("expected joined player to start, got: %s", msg)
	}
	summary, err = svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil || summary.Phase == uno.Lobby {
		t.Fatalf("expected game started: %+v, err: %v", summary, err)
	}
	if summary.OwnerID != 1 {
		t.Fatalf("starting must not transfer ownership, owner = %d", summary.OwnerID)
	}
}

// The lobby ▶️ Iniciar button follows the same rule as /start.
func TestStartButtonByJoinedPlayerAndSpectatorBarred(t *testing.T) {
	mockAPI := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	renderer := NewRenderer(NewUserCache(100))
	tokens := NewTokenStore(1000, 100, time.Now, nil)
	cbHandler := NewCallbackHandler(mockAPI, svc, renderer, tokens, nil)
	ctx := context.Background()
	chatID := game.ChatID(-100300)

	outcome, err := svc.Create(ctx, game.Actor{PlayerID: 1, ChatID: chatID}, game.CreateRequest{
		ChatName: "UNO Button",
		Rules:    uno.BotRules(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	view := outcome.View
	for _, id := range []uno.PlayerID{2, 3} {
		outcome, err = svc.Apply(ctx, game.Actor{PlayerID: id, ChatID: chatID}, view.GameID,
			uno.Action{Type: uno.JoinGame, PlayerID: id, Revision: view.Revision})
		if err != nil {
			t.Fatalf("join %d: %v", id, err)
		}
		view = outcome.View
	}

	press := func(id int64) string {
		cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
			ID:   "cq_start",
			Data: "start_" + string(view.GameID),
			From: telego.User{ID: id},
			Message: &telego.Message{
				MessageID: 77,
				Chat:      telego.Chat{ID: int64(chatID), Type: "supergroup"},
			},
		})
		return mockAPI.AnsweredCallbacks[len(mockAPI.AnsweredCallbacks)-1].Text
	}

	if answer := press(9); !strings.Contains(answer, "Apenas jogadores inscritos podem iniciar a partida") {
		t.Fatalf("expected spectator notice on button, got: %s", answer)
	}
	if summary, _ := svc.FindChatGame(ctx, chatID); summary.Phase != uno.Lobby {
		t.Fatalf("spectator button press must not start the game: %+v", summary)
	}

	press(2)
	if summary, _ := svc.FindChatGame(ctx, chatID); summary.Phase == uno.Lobby {
		t.Fatalf("expected joined player button press to start the game: %+v", summary)
	}
}

func TestRenderLobbyStates(t *testing.T) {
	cache := NewUserCache(10)
	cache.Put(1, "Ana", "")
	cache.Put(2, "Beto", "")
	cache.Put(3, "Caio", "")
	renderer := NewRenderer(cache)
	player := func(id uno.PlayerID) game.PublicPlayer {
		return game.PublicPlayer{ID: id, Status: uno.Playing}
	}
	base := game.PublicGameView{GameID: "g1", ChatID: -1001, OwnerID: 1, Phase: uno.Lobby}

	cases := []struct {
		name    string
		players []game.PublicPlayer
		locked  bool
		want    string
	}{
		{
			name:    "normal",
			players: []game.PublicPlayer{player(1), player(2), player(3)},
			want:    "🎮 <b>Partida de UNO</b> · 3/10 jogadores\n\n1. Ana 👑\n2. Beto\n3. Caio\n\n/join pra entrar · /start pra iniciar",
		},
		{
			name:    "one player",
			players: []game.PublicPlayer{player(1)},
			want:    "🎮 <b>Partida de UNO</b> · 1/10 jogadores\n\n1. Ana 👑\n\n/join pra entrar · mínimo de 2 jogadores pra iniciar",
		},
		{
			name:    "locked",
			players: []game.PublicPlayer{player(1), player(2), player(3)},
			locked:  true,
			want:    "🎮 <b>Partida de UNO</b> · 3/10 jogadores\n\n1. Ana 👑\n2. Beto\n3. Caio\n\n🔒 Partida trancada · /start pra iniciar",
		},
		{
			name:    "locked with one player",
			players: []game.PublicPlayer{player(1)},
			locked:  true,
			want:    "🎮 <b>Partida de UNO</b> · 1/10 jogadores\n\n1. Ana 👑\n\n🔒 Partida trancada · mínimo de 2 jogadores pra iniciar",
		},
		{
			name: "empty",
			want: "🎮 <b>Partida de UNO</b> · 0/10 jogadores\n\n<i>Nenhum jogador inscrito ainda.</i>\n\n/join pra entrar · mínimo de 2 jogadores pra iniciar",
		},
	}
	for _, tc := range cases {
		view := base
		view.Players = tc.players
		view.Locked = tc.locked
		if got := renderer.RenderLobby(view); got != tc.want {
			t.Errorf("%s lobby:\n got: %q\nwant: %q", tc.name, got, tc.want)
		}
	}
}
