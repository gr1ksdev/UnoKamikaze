package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

// Phase B (2026-12-29): game messages follow the player's language in
// all four languages, not just the entry surfaces.
func TestGameMessagesInFourLanguages(t *testing.T) {
	r := NewRenderer(NewUserCache(100))
	r.userCache.Put(11, "Ana", "")
	r.userCache.Put(22, "Bia", "")
	top := uno.Card{Color: uno.Red, Rank: uno.Seven}
	view := game.PublicGameView{
		Phase: uno.TakingTurn, CurrentTurn: 11, TopCard: &top,
		DrawCounter: 4, Direction: 1,
		Players: []game.PublicPlayer{
			{ID: 11, Name: "Ana", CardCount: 1, Active: true, Status: uno.Playing},
			{ID: 22, Name: "Bia", CardCount: 3, Active: true, Status: uno.Playing},
		},
		Order: []uno.PlayerID{11, 22},
	}
	lobby := game.PublicGameView{Phase: uno.Lobby, Players: view.Players}
	for _, tc := range []struct {
		lang      i18n.Lang
		lobby     string
		turn      string
		draw      string
		chooseCol string
	}{
		{i18n.PT, "Lobby iniciado", "Vez de:", "Compra acumulada: 4 cartas", "escolha uma cor"},
		{i18n.EN, "Lobby started", "Turn:", "Accumulated draw: 4 cards", "choose a color"},
		{i18n.ES, "Lobby iniciado", "Turno de:", "Robo acumulado: 4 cartas", "elige un color"},
		{i18n.RU, "Лобби создано", "Ходит:", "Накоплено к взятию: 4 карты", "выберите цвет"},
	} {
		if got := r.RenderLobby(tc.lang, lobby); !strings.Contains(got, tc.lobby) {
			t.Errorf("%s lobby = %q, want %q", tc.lang, got, tc.lobby)
		}
		state := r.RenderPublicState(tc.lang, view)
		for _, want := range []string{tc.turn, tc.draw, "UNO!"} {
			if !strings.Contains(state, want) {
				t.Errorf("%s state missing %q: %s", tc.lang, want, state)
			}
		}
		choosing := view
		choosing.Phase = uno.ChoosingColor
		choosing.ColorChooserID = 11
		if got := r.RenderDecision(tc.lang, choosing); !strings.Contains(got, tc.chooseCol) {
			t.Errorf("%s decision = %q, want %q", tc.lang, got, tc.chooseCol)
		}
		if tc.lang != i18n.PT && strings.Contains(state, "Vez de") {
			t.Errorf("%s state leaked Portuguese: %s", tc.lang, state)
		}
	}
}

// Group rule: the message follows whoever triggered it. A Russian
// creator opens a Russian lobby, a Portuguese joiner gets a Portuguese
// confirmation, an English starter starts in English.
func TestGroupMessagesFollowTheActor(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	h := NewCommandHandler(api, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unobot", nil)
	chat := telego.Chat{ID: -777, Type: "supergroup", Title: "Grupo"}
	send := func(id int64, code, text string) {
		h.HandleMessage(t.Context(), &telego.Message{
			Chat: chat,
			From: &telego.User{ID: id, FirstName: "P", LanguageCode: code},
			Text: text,
		})
	}
	send(1, "ru", "/newgame@unobot")
	if got := api.LastSentMessage(); !strings.Contains(got, "Лобби создано") {
		t.Fatalf("lobby should follow the Russian creator: %s", got)
	}
	send(1, "ru", "/join@unobot")
	send(2, "pt-br", "/join@unobot")
	if got := api.LastSentMessage(); !strings.Contains(got, "Você entrou na partida") {
		t.Fatalf("join confirmation should follow the Portuguese joiner: %s", got)
	}
	send(2, "en", "/start@unobot")
	if got := api.LastSentMessage(); !strings.Contains(got, "Game started!") || !strings.Contains(got, "Turn:") && !strings.Contains(got, "choose a color") {
		t.Fatalf("start should follow the English starter: %s", got)
	}
	// Errors follow the actor too.
	send(3, "es", "/join@unobot")
	// Game already started; a late join may succeed, so use a fresh chat
	// for the no-game error instead.
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -778, Type: "supergroup"},
		From: &telego.User{ID: 3, FirstName: "P", LanguageCode: "es"},
		Text: "/join@unobot",
	})
	if got := api.LastSentMessage(); !strings.Contains(got, "No hay partida abierta") {
		t.Fatalf("error should follow the Spanish actor: %s", got)
	}
}

// A saved manual choice wins over the Telegram language_code for game
// messages too, exactly like the entry surfaces.
func TestSavedLanguageWinsForGameMessages(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	h := NewCommandHandler(api, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unobot", nil)
	h.languages = &fakeLanguageStore{saved: map[int64]string{1: "es"}}
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -779, Type: "supergroup", Title: "Grupo"},
		From: &telego.User{ID: 1, FirstName: "Gabriel", LanguageCode: "pt-br"},
		Text: "/newgame@unobot",
	})
	if got := api.LastSentMessage(); !strings.Contains(got, "Lobby iniciado") || !strings.Contains(got, "Usa /join") {
		t.Fatalf("saved Spanish should win over pt-br code: %s", got)
	}
}

// System messages have no actor: the auto-skip follows the player who
// must act next, end-of-game points follow the winner.
func TestSystemMessagesFollowNextPlayerAndWinner(t *testing.T) {
	svc, _ := game.NewService()
	view := createStartedGame(t, svc, -101, uno.BotRules())
	api := newMockBotAPI()
	b := New(api, svc, nil, nil, time.Minute, nil)
	b.SetTurnTimeout(time.Nanosecond)
	defer b.dispatcher.Stop(time.Second)
	// Whoever is next after the skip speaks Russian; the skipped
	// player speaks Portuguese. The notice must be Russian.
	seedSeenLanguage(b, i18n.PT, 11)
	seedSeenLanguage(b, i18n.RU, 22)
	candidate := svc.ExpiredTurns(t.Context(), time.Nanosecond)[0]
	next := uno.PlayerID(11)
	if candidate.PlayerID == 11 {
		next = 22
	}
	seedSeenLanguage(b, i18n.RU, int64(next))
	if !b.enqueueAutoSkip(candidate) {
		t.Fatal("timeout admission failed")
	}
	flushChat(t, b, view.ChatID)
	if got := api.LastSentMessage(); !strings.Contains(got, "Ходит:") {
		t.Fatalf("auto-skip should follow the next player (ru): %s", got)
	}

	// Points follow the winner, even when the context speaks Portuguese.
	seedSeenLanguage(b, i18n.ES, 1)
	b.notifyPoints(withLanguage(context.Background(), i18n.PT), ranking.Result{
		ChatID:        -100,
		RankingSystem: groups.Legacy,
		Players: []ranking.Player{
			{UserID: 1, DisplayName: "Ana", Position: 1, FinalStatus: "playing", Score: 1000},
			{UserID: 2, DisplayName: "Bia", Position: 2, FinalStatus: "playing", Score: 0},
		},
	})
	found := false
	for _, msg := range api.SentMessages {
		if strings.Contains(msg.Text, "Partida terminada") {
			found = true
		}
	}
	if !found {
		t.Fatalf("points should follow the Spanish winner: %+v", api.SentMessages)
	}
}

// The inline hand is individual: each player sees it in their own
// language.
func TestInlineHandFollowsEachPlayer(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	b := newTestBot(api, svc, nil, nil, time.Minute, nil)
	defer b.dispatcher.Stop(time.Second)
	chat := telego.Chat{ID: -780, Type: "supergroup", Title: "Grupo"}
	for _, tc := range []struct {
		id   int64
		code string
		text string
	}{
		{1, "ru", "/newgame@unokamikaze"},
		{1, "ru", "/join@unokamikaze"},
		{2, "es", "/join@unokamikaze"},
	} {
		b.cmdHandler.HandleMessage(t.Context(), &telego.Message{
			Chat: chat,
			From: &telego.User{ID: tc.id, FirstName: "P", LanguageCode: tc.code},
			Text: tc.text,
		})
	}
	for _, tc := range []struct {
		id   int64
		code string
		want string
	}{
		{1, "ru", "Игра ещё не началась"},
		{2, "es", "La partida aún no comenzó"},
	} {
		api.AnsweredInlines = nil
		b.inlineHandler.HandleInlineQuery(t.Context(), &telego.InlineQuery{
			ID:   "q",
			From: telego.User{ID: tc.id, FirstName: "P", LanguageCode: tc.code},
		})
		if len(api.AnsweredInlines) != 1 || len(api.AnsweredInlines[0].Results) == 0 {
			t.Fatalf("inline answer missing for %s", tc.code)
		}
		article, ok := api.AnsweredInlines[0].Results[0].(*telego.InlineQueryResultArticle)
		if !ok || !strings.Contains(article.Title, tc.want) {
			t.Fatalf("inline hand for %s = %+v, want title %q", tc.code, api.AnsweredInlines[0].Results[0], tc.want)
		}
	}
	// No game at all is localized too.
	api.AnsweredInlines = nil
	b.inlineHandler.HandleInlineQuery(t.Context(), &telego.InlineQuery{
		ID:   "q2",
		From: telego.User{ID: 99, FirstName: "P", LanguageCode: "en"},
	})
	article, ok := api.AnsweredInlines[0].Results[0].(*telego.InlineQueryResultArticle)
	if !ok || !strings.Contains(article.Title, "You are not in any game") {
		t.Fatalf("no-game inline = %+v", api.AnsweredInlines[0].Results[0])
	}
}

// /settings renders in the actor's language, buttons included.
func TestSettingsInFourLanguages(t *testing.T) {
	r := NewRenderer(nil)
	for _, tc := range []struct {
		lang    i18n.Lang
		title   string
		victory string
	}{
		{i18n.PT, "Configuração do Grupo", "Vitória"},
		{i18n.EN, "Group Settings", "Victory"},
		{i18n.ES, "Configuración del grupo", "Victoria"},
		{i18n.RU, "Настройки группы", "Победы"},
	} {
		text := r.RenderGroupConfig(tc.lang, groups.Defaults(-1), true)
		if !strings.Contains(text, tc.title) {
			t.Errorf("%s settings missing %q: %s", tc.lang, tc.title, text)
		}
		buttons := makeGroupConfigButtons(tc.lang, groups.Defaults(-1))
		if buttons.InlineKeyboard[0][0].Text != tc.victory {
			t.Errorf("%s victory button = %q, want %q", tc.lang, buttons.InlineKeyboard[0][0].Text, tc.victory)
		}
	}
}

// Commands in /help must stay tappable: plain text, never <code>,
// in the rich collapsible help, the commands panel and the plain
// fallback, in every language.
func TestHelpCommandsAreClickable(t *testing.T) {
	for _, lang := range i18n.All {
		for name, text := range map[string]string{
			"rich help":     renderHelpRich(lang, "unobot"),
			"commands rich": renderCommandsRich(lang, "unobot"),
			"plain help":    RenderHelpLang(lang, "unobot"),
		} {
			if strings.Contains(text, "<code>") {
				t.Errorf("%s %s wraps commands in <code>: %s", lang, name, text)
			}
			if !strings.Contains(text, "/newgame") || !strings.Contains(text, "/help") {
				t.Errorf("%s %s missing commands: %s", lang, name, text)
			}
		}
		rich := renderHelpRich(lang, "unobot")
		if !strings.Contains(rich, "<details>") || !strings.Contains(rich, "<li>/newgame — ") {
			t.Errorf("%s rich help lost collapsible plain commands: %s", lang, rich)
		}
	}
}

// No user-facing surface says Kamikaze anymore, in any language. The
// bot username is an identifier, so the sweep uses a neutral one.
func TestNoKamikazeInUserTexts(t *testing.T) {
	r := NewRenderer(NewUserCache(100))
	view := game.PublicGameView{Phase: uno.Lobby, Players: []game.PublicPlayer{{ID: 1}, {ID: 2}}}
	for _, lang := range i18n.All {
		surfaces := []string{
			renderWelcomeShort(lang),
			renderWelcomeRich(lang),
			renderHowToRich(lang, "unobot"),
			renderCommandsRich(lang, "unobot"),
			renderHelpRich(lang, "unobot"),
			RenderHelpLang(lang, "unobot"),
			r.RenderLobby(lang, view),
			r.RenderGroupConfig(lang, groups.Defaults(-1), true),
			r.RenderGroupWelcome(lang, groups.Defaults(-1)),
			RenderGlobalSwapConfig(lang, true),
		}
		challenge, _ := renderX1Challenge(lang, view)
		surfaces = append(surfaces, challenge, renderX1Expired(lang))
		for _, text := range surfaces {
			if strings.Contains(strings.ToLower(text), "kamikaze") {
				t.Errorf("%s surface still says Kamikaze: %s", lang, text)
			}
		}
	}
}
