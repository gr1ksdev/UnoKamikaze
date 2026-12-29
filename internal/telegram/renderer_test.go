package telegram

import (
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"html"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

func TestUserCache_HtmlEscapeAndEviction(t *testing.T) {
	cache := NewUserCache(2)
	renderer := NewRenderer(cache)
	renderer.SetBotID(999)

	cache.Put(1, "Alice <alert>", "alice_evil")
	cache.Put(2, "Bob & Co", "")

	link1 := renderer.PlayerLink(i18n.PT, 1, game.PublicGameView{})
	if !strings.Contains(link1, "Alice &lt;alert&gt;") || strings.Contains(link1, "alice_evil") {
		t.Errorf("expected escaped html link, got: %s", link1)
	}

	link2 := renderer.PlayerLink(i18n.PT, 2, game.PublicGameView{})
	if !strings.Contains(link2, "Bob &amp; Co") {
		t.Errorf("expected escaped html link, got: %s", link2)
	}

	// Put 3rd -> 1 should be evicted from cache and fallback to Jogador 1
	cache.Put(3, "Carol", "carol")

	link1Fallback := renderer.PlayerLink(i18n.PT, 1, game.PublicGameView{})
	if !strings.Contains(link1Fallback, "Jogador 1") {
		t.Errorf("expected evicted user to fallback to Jogador 1, got: %s", link1Fallback)
	}
}

func TestCardRepr(t *testing.T) {
	red7 := uno.Card{ID: "c1", Color: uno.Red, Rank: uno.Seven}
	reprRed7 := CardRepr(i18n.PT, red7)
	if reprRed7 != "❤️ 7" {
		t.Errorf("expected '❤️ 7', got %q", reprRed7)
	}

	wild := uno.Card{ID: "c2", Color: uno.NoColor, Rank: uno.Wild}
	reprWild := CardRepr(i18n.PT, wild)
	if reprWild != "🌈 Coringa" {
		t.Errorf("expected '🌈 Coringa', got %q", reprWild)
	}

	wild4 := uno.Card{ID: "c3", Color: uno.NoColor, Rank: uno.WildDrawFour}
	reprWild4 := CardRepr(i18n.PT, wild4)
	if reprWild4 != "🌈+4 Coringa Comprar 4" {
		t.Errorf("expected '🌈+4 Coringa Comprar 4', got %q", reprWild4)
	}

	blueDraw := uno.Card{ID: "c4", Color: uno.Blue, Rank: uno.DrawTwo}
	reprBlueDraw := CardRepr(i18n.PT, blueDraw)
	if !strings.Contains(reprBlueDraw, "+2") {
		t.Errorf("expected +2 in draw card, got %q", reprBlueDraw)
	}
}

func TestRenderer_WelcomeAndHelp(t *testing.T) {
	welcome := renderWelcomeShort(i18n.PT) + renderHowTo(i18n.PT, "ExampleBot")
	for _, expected := range []string{
		"Bem-vindo ao Uno!",
		"/newgame",
		"/join",
		"/start",
		"@ExampleBot",
		"<b>via @ExampleBot</b>",
		"/close",
		"📜 Regras",
		"Empilhamento",
		"Blefe do +4",
		"Trocar cartas",
	} {
		if !strings.Contains(welcome, expected) {
			t.Fatalf("welcome is missing %q: %s", expected, welcome)
		}
	}
	if strings.Contains(welcome, "<code>") {
		t.Fatalf("welcome wraps commands in <code>, making them non-clickable: %s", welcome)
	}
	if strings.Contains(welcome, "Kamikaze") {
		t.Fatalf("welcome still says Kamikaze: %s", welcome)
	}

	help := RenderHelpLang(i18n.PT, "ExampleBot")
	if strings.Contains(help, "<code>/") {
		t.Fatalf("help wraps commands in <code>, making them non-clickable: %s", help)
	}
	if strings.Count(help, "<blockquote>") != 2 || strings.Count(help, "</blockquote>") != 2 {
		t.Fatalf("help blockquotes are malformed: %s", help)
	}
	for _, expected := range []string{"<b>/start</b>", "<b>/help</b>", "<b>/newgame</b>", "<b>/importranking</b>", "<b>/reset</b>", "Limpa partidas perdidas ou inacabadas", "@ExampleBot", "Go (Golang)", "@unopybot", "📜 Regras", "Empilhamento", "Blefe do +4", "Trocar cartas"} {
		if !strings.Contains(help, expected) {
			t.Fatalf("help is missing %q: %s", expected, help)
		}
	}
	if strings.Contains(strings.ToLower(help), "caseiro") {
		t.Fatalf("help still mentions a single game mode by name: %s", help)
	}
}

func TestRenderer_HelpListsEveryMenuCommand(t *testing.T) {
	help := RenderHelpLang(i18n.PT, "ExampleBot")
	for _, id := range groupMenuOrder {
		if !strings.Contains(help, commandName(id)) {
			t.Fatalf("help is missing %s", commandName(id))
		}
	}
}

func TestRenderer_RenderLobbyAndState(t *testing.T) {
	cache := NewUserCache(10)
	cache.Put(10, "Alice", "alice")
	cache.Put(20, "Bob", "bob")
	renderer := NewRenderer(cache)

	lobbyView := game.PublicGameView{
		GameID:  "g1",
		ChatID:  -1001,
		OwnerID: 10,
		Rules:   uno.BotRules(),
		Players: []game.PublicPlayer{{ID: 10, CardCount: 0}, {ID: 20, CardCount: 0}},
		Phase:   uno.Lobby,
	}

	lobbyText := renderer.RenderLobby(i18n.PT, lobbyView)
	if strings.Contains(lobbyText, "Alice") || strings.Contains(lobbyText, "Bob") || strings.Contains(lobbyText, "👑") {
		t.Errorf("lobby must name no players and show no owner: %s", lobbyText)
	}
	if !strings.Contains(lobbyText, "Lobby iniciado!") {
		t.Errorf("expected lobby title: %s", lobbyText)
	}
	if !strings.Contains(lobbyText, "/start") {
		t.Errorf("expected /start mentioned for 2+ players: %s", lobbyText)
	}

	topCard := uno.Card{ID: "c10", Color: uno.Green, Rank: uno.Five}
	playView := game.PublicGameView{
		GameID:      "g1",
		ChatID:      -1001,
		OwnerID:     10,
		Rules:       uno.BotRules(),
		Phase:       uno.TakingTurn,
		CurrentTurn: 20,
		Direction:   1,
		ActiveColor: uno.Green,
		TopCard:     &topCard,
		Order:       []uno.PlayerID{10, 20},
		Players: []game.PublicPlayer{
			{ID: 10, CardCount: 4, Active: true},
			{ID: 20, CardCount: 1, Active: true},
		},
	}

	stateText := renderer.RenderPublicState(i18n.PT, playView)
	if strings.Contains(stateText, "UnoKamikaze") {
		t.Errorf("expected no UnoKamikaze header in state text: %s", stateText)
	}
	if strings.Contains(stateText, "cartas") {
		t.Errorf("expected no cartas count in state text: %s", stateText)
	}
	if !strings.Contains(stateText, "UNO!") {
		t.Errorf("expected UNO warning for 1 card: %s", stateText)
	}
	if !strings.Contains(stateText, "💚 5") {
		t.Errorf("expected top card in state text: %s", stateText)
	}
	if strings.Contains(stateText, "Direção:") || strings.Contains(stateText, "Sentido horário") {
		t.Errorf("expected no redundant direction line: %s", stateText)
	}
	if !strings.Contains(stateText, " → ") {
		t.Errorf("expected clockwise direction between players: %s", stateText)
	}

	reverseView := playView
	reverseView.Direction = -1
	reverseText := renderer.RenderPublicState(i18n.PT, reverseView)
	if strings.Contains(reverseText, "Direção:") || strings.Contains(reverseText, "Sentido anti-horário") {
		t.Errorf("expected no redundant reverse direction line: %s", reverseText)
	}
	if !strings.Contains(reverseText, " → ") {
		t.Errorf("expected counter-clockwise direction between players: %s", reverseText)
	}
}

func TestRenderer_RenderActionConfirmation(t *testing.T) {
	cache := NewUserCache(10)
	cache.Put(10, "Alice", "alice")
	cache.Put(20, "Bob", "bob")
	renderer := NewRenderer(cache)

	topCard := uno.Card{ID: "c1", Color: uno.Red, Rank: uno.Three}
	outcome := game.Outcome{
		View: game.PublicGameView{
			GameID:      "g1",
			ChatID:      -1001,
			Phase:       uno.TakingTurn,
			CurrentTurn: 20,
			Direction:   -1,
			ActiveColor: uno.Red,
			TopCard:     &topCard,
			Order:       []uno.PlayerID{10, 20},
			Players: []game.PublicPlayer{
				{ID: 10, CardCount: 3, Active: true},
				{ID: 20, CardCount: 5, Active: true},
			},
		},
		Events: []uno.Event{
			{Type: uno.CardPlayed, PlayerID: 10, CardID: "c1"},
			{Type: uno.DirectionChanged, PlayerID: 10, Direction: -1},
		},
	}

	text := renderer.RenderActionConfirmation(i18n.PT, 10, uno.Action{Type: uno.PlayCard, PlayerID: 10}, outcome)
	if !strings.Contains(text, "Vez de:") || !strings.Contains(text, "Bob") {
		t.Errorf("unexpected action confirmation text: %s", text)
	}
}

func TestRenderer_RenderCallBluffConfirmation(t *testing.T) {
	cache := NewUserCache(100)
	cache.Put(10, "Alice", "alice")
	cache.Put(20, "Bob", "bob")
	renderer := NewRenderer(cache)

	// 1. Bluff caught
	outcomeCaught := game.Outcome{
		View: game.PublicGameView{
			GameID:      "g1",
			Phase:       uno.TakingTurn,
			CurrentTurn: 10,
			Players: []game.PublicPlayer{
				{ID: 10, CardCount: 5, Active: true},
				{ID: 20, CardCount: 3, Active: true},
			},
		},
		Events: []uno.Event{
			{Type: uno.BluffCalled, PlayerID: 20, TargetID: 10, Success: true, Count: 4},
			{Type: uno.CardsDrawn, PlayerID: 10, Count: 4},
		},
	}
	textCaught := renderer.RenderActionConfirmation(i18n.PT, 20, uno.Action{Type: uno.CallBluff, PlayerID: 20}, outcomeCaught)
	if !strings.Contains(textCaught, "Blefe pego!") || !strings.Contains(textCaught, "Alice") ||
		!strings.Contains(textCaught, "4 cartas") || !strings.Contains(textCaught, "Vez de:") {
		t.Errorf("unexpected caught confirmation text: %s", textCaught)
	}

	// 2. Bluff failed
	outcomeFailed := game.Outcome{
		View: game.PublicGameView{
			GameID:      "g1",
			Phase:       uno.TakingTurn,
			CurrentTurn: 10,
			Players: []game.PublicPlayer{
				{ID: 10, CardCount: 1, Active: true},
				{ID: 20, CardCount: 8, Active: true},
			},
		},
		Events: []uno.Event{
			{Type: uno.BluffCalled, PlayerID: 20, TargetID: 10, Success: false, Count: 6},
			{Type: uno.CardsDrawn, PlayerID: 20, Count: 6},
		},
	}
	textFailed := renderer.RenderActionConfirmation(i18n.PT, 20, uno.Action{Type: uno.CallBluff, PlayerID: 20}, outcomeFailed)
	if !strings.Contains(textFailed, "não blefou!") || !strings.Contains(textFailed, "Alice") ||
		!strings.Contains(textFailed, "Bob") || !strings.Contains(textFailed, "6 cartas") ||
		!strings.Contains(textFailed, "Vez de:") {
		t.Errorf("unexpected failed confirmation text: %s", textFailed)
	}
}

func TestRendererMentionTargetsFollowResultingTurn(t *testing.T) {
	cache := NewUserCache(100)
	cache.Put(11, `Alice <&"'>`, "alice")
	cache.Put(22, "Bob", "bob")
	cache.Put(33, "Carol", "")
	r := NewRenderer(cache)
	r.SetBotID(999)
	for _, tc := range []struct {
		name                string
		phase               uno.Phase
		closed              bool
		turn, chooser, real uno.PlayerID
	}{
		{"lobby", uno.Lobby, false, 0, 0, 0},
		{"alice_turn", uno.TakingTurn, false, 11, 0, 11},
		{"bob_turn", uno.TakingTurn, false, 22, 0, 22},
		{"color", uno.ChoosingColor, false, 11, 11, 11},
		{"finished", uno.Finished, true, 0, 0, 0},
		{"closed_overrides_turn", uno.TakingTurn, true, 11, 0, 0},
		{"phase_overrides_turn", uno.Finished, false, 11, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := game.PublicGameView{
				GameID: "test", OwnerID: 11, Rules: uno.BotRules(), Phase: tc.phase,
				Closed: tc.closed, CurrentTurn: tc.turn, ColorChooserID: tc.chooser,
				Direction: 1, ActiveColor: uno.Red, TopCard: &uno.Card{Color: uno.Red, Rank: uno.One},
				Players: []game.PublicPlayer{{ID: 11, Active: true, CardCount: 1}, {ID: 22, Active: true, CardCount: 3}, {ID: 33}},
				Order:   []uno.PlayerID{11, 22}, Placements: []uno.Placement{{PlayerID: 33, Position: 1, WentOut: true}},
			}
			text := r.RenderPublicState(i18n.PT, v)
			if tc.phase == uno.Lobby {
				// The lobby mentions nobody: no names, no owner.
				text = r.RenderLobby(i18n.PT, v)
				if strings.Contains(text, "tg://user") {
					t.Fatalf("lobby must not mention anyone: %s", text)
				}
			} else {
				assertMentionTargets(t, text, cache, tc.real, 999)
			}
			for _, action := range []uno.ActionType{uno.PlayCard, uno.DrawCard, uno.PassTurn, uno.ChooseColor} {
				out := game.Outcome{View: v, Events: []uno.Event{
					{Type: uno.CardsDrawn, PlayerID: 11, Count: 2},
					{Type: uno.PlayerSkipped, PlayerID: 22},
					{Type: uno.PlayerWon, PlayerID: 33, Position: 1},
				}}
				confirmation := r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: action, Color: uno.Blue}, out)
				if confirmation != "" {
					assertMentionTargets(t, confirmation, cache, tc.real, 999)
				}
				if (tc.closed || tc.phase == uno.Finished) && strings.Contains(confirmation, "Vez de:") {
					t.Fatalf("turn after closure: %s", confirmation)
				}
			}
		})
	}
}

func assertMentionTargets(t *testing.T, text string, cache *UserCache, real uno.PlayerID, botID int64) {
	t.Helper()
	links := regexp.MustCompile(`<a href="tg://user\?id=([0-9]+)">(?:<b>)?([^<]*)(?:</b>)?</a>`).FindAllStringSubmatch(text, -1)
	if len(links) == 0 {
		t.Fatalf("missing mentions: %s", text)
	}
	for _, link := range links {
		found := false
		for _, id := range []uno.PlayerID{11, 22, 33} {
			known := false
			for _, lang := range i18n.All {
				if link[2] == html.EscapeString(cache.GetRawNameLang(lang, id)) {
					known = true
					break
				}
			}
			if !known {
				continue
			}
			found = true
			want := botID
			if id == real {
				want = int64(id)
			}
			if link[1] != strconv.FormatInt(want, 10) {
				t.Errorf("name %s targets %s, want %d", link[2], link[1], want)
			}
		}
		if !found {
			t.Errorf("unknown or improperly escaped name: %s", link[2])
		}
	}
}

func TestRendererMissingIdentityAndContext(t *testing.T) {
	r := NewRenderer(nil)
	r.userCache.Put(11, "A <&>", "")
	view := game.PublicGameView{Phase: uno.TakingTurn, CurrentTurn: 11}
	if got := r.PlayerLink(i18n.PT, 11, view); got != "A &lt;&amp;&gt;" {
		t.Fatalf("renderer without bot identity: %s", got)
	}
	r.SetBotID(999)
	if got := r.PlayerLink(i18n.PT, 11, game.PublicGameView{}); got != `<a href="tg://user?id=999">A &lt;&amp;&gt;</a>` {
		t.Fatal(got)
	}
	if got := r.PlayerLink(i18n.PT, 44, game.PublicGameView{}); got != `<a href="tg://user?id=999">Jogador 44</a>` {
		t.Fatal(got)
	}
}

func TestGameButtonsRespectLifecycle(t *testing.T) {
	for _, phase := range []uno.Phase{uno.Lobby, uno.TakingTurn, uno.ChoosingColor, uno.Finished} {
		v := game.PublicGameView{GameID: "context", Phase: phase}
		markup := makeGameButtons(i18n.PT, v)
		if phase == uno.Finished {
			if markup != nil {
				t.Fatal("terminal keyboard")
			}
			continue
		}
		if markup == nil || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
			t.Fatalf("expected a single hand button: %+v", markup)
		}
		button := markup.InlineKeyboard[0][0]
		if phase == uno.Lobby {
			if button.Text != "▶️ Iniciar" || button.CallbackData != "start_context" {
				t.Fatalf("lobby button does not start the game: %+v", button)
			}
		} else {
			if button.Text != "🃏 Suas cartas" {
				t.Fatalf("unexpected button text: %+v", button)
			}
			if button.SwitchInlineQueryCurrentChat == nil || *button.SwitchInlineQueryCurrentChat != "" {
				t.Fatalf("hand button exposed an internal identifier: %+v", button)
			}
		}
		v.Closed = true
		if makeGameButtons(i18n.PT, v) != nil {
			t.Fatal("closed view offered keyboard")
		}
	}
}

func TestRenderer_RenderGroupConfig(t *testing.T) {
	r := NewRenderer(nil)

	tests := []struct {
		name           string
		system         groups.RankingSystem
		wantRankHeader string
		wantRankBlock  string
		unwantSummary  string
	}{
		{
			name:           "Legacy",
			system:         groups.Legacy,
			wantRankHeader: "<blockquote><b>🏆 Vitória</b>",
			wantRankBlock:  "<blockquote><b>🏆 Vitória</b>\n<i>Quem não ficou em último recebe +1 ponto.</i></blockquote>",
			unwantSummary:  "🏆 Colocação",
		},
		{
			name:           "Updated",
			system:         groups.Updated,
			wantRankHeader: "<blockquote><b>🏆 Colocação</b>",
			wantRankBlock:  "<blockquote><b>🏆 Colocação</b>\n<i>Os pontos seguem a posição final: quanto melhor, mais pontos.</i></blockquote>",
			unwantSummary:  "🏆 Vitória",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := r.RenderGroupConfig(i18n.PT, groups.Config{ChatID: 42, RankingSystem: tc.system}, true)

			if !strings.Contains(got, "⚙️ <b>Configuração do Grupo</b>") {
				t.Fatalf("missing title in: %s", got)
			}
			if !strings.Contains(got, tc.wantRankHeader) {
				t.Fatalf("missing rank header %q in: %s", tc.wantRankHeader, got)
			}
			if !strings.Contains(got, tc.wantRankBlock) {
				t.Fatalf("missing rank blockquote %q in: %s", tc.wantRankBlock, got)
			}
			if strings.Contains(got, tc.unwantSummary) {
				t.Fatalf("unexpected rank summary %q in: %s", tc.unwantSummary, got)
			}
			if strings.Contains(got, "Clássico") {
				t.Fatalf("classic mode resurfaced in: %s", got)
			}
			if strings.Contains(got, "Privacidade") {
				t.Fatalf("privacy resurfaced in: %s", got)
			}

			if count := strings.Count(got, "<blockquote>"); count != 2 {
				t.Fatalf("expected 2 <blockquote> tags, got %d in: %s", count, got)
			}
			if count := strings.Count(got, "</blockquote>"); count != 2 {
				t.Fatalf("expected 2 </blockquote> tags, got %d in: %s", count, got)
			}
		})
	}
}
