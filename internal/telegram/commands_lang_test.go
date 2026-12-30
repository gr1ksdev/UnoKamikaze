package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/mymmrac/telego"
)

func TestResolveCommandOnlyAcceptsEnglish(t *testing.T) {
	for _, tc := range []struct {
		accepted string
		want     commandID
	}{
		{"newgame", cmdNew},
		{"join", cmdJoin},
		{"settings", cmdConfig},
		{"help", cmdHelp},
	} {
		if id, ok := resolveCommand(tc.accepted); !ok || id != tc.want {
			t.Fatalf("%s should resolve to %s, got %s %v", tc.accepted, tc.want, id, ok)
		}
	}
	for _, rejected := range []string{"novo", "entrar", "iniciar", "ajuda", "config", "pular"} {
		if _, ok := resolveCommand(rejected); ok {
			t.Fatalf("Portuguese command /%s must not be accepted", rejected)
		}
	}
}

func TestCommandListIsEnglishWithLocalizedDescriptions(t *testing.T) {
	names := groupCommandNames()
	for _, want := range []string{"newgame", "join", "start", "help", "settings", "x1new", "x1history"} {
		if !contains(names, want) {
			t.Fatalf("menu missing /%s", want)
		}
	}
	for _, forbidden := range []string{"novo", "entrar", "ajuda", "config"} {
		if contains(names, forbidden) {
			t.Fatalf("menu exposes /%s", forbidden)
		}
	}
	for _, lang := range i18n.All {
		for _, cmd := range commandList(lang) {
			if cmd.Description == "" || strings.Contains(cmd.Description, "https://") {
				t.Fatalf("missing %s description for /%s", lang, cmd.Command)
			}
			if cmd.Command == "language" {
				t.Fatal("menu must not expose a /language command; language is a button")
			}
		}
		for _, cmd := range privateCommandList(lang) {
			if cmd.Description == "" {
				t.Fatalf("missing %s private description for /%s", lang, cmd.Command)
			}
			if cmd.Command == "language" {
				t.Fatal("private menu must not expose a /language command")
			}
		}
	}
}

func TestGroupAcceptsOnlyEnglishCommands(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	h := NewCommandHandler(api, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
	chat := telego.Chat{ID: -55, Type: "supergroup"}
	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}, Text: "/newgame@unokamikaze"})
	summary, err := svc.FindChatGame(t.Context(), -55)
	if err != nil {
		t.Fatal(err)
	}

	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "PT"}, Text: "/entrar@unokamikaze"})
	view, _ := svc.PublicView(t.Context(), summary.GameID)
	if len(view.Players) != 0 {
		t.Fatal("Portuguese command was accepted")
	}

	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "EN"}, Text: "/join@unokamikaze"})
	view, _ = svc.PublicView(t.Context(), summary.GameID)
	if len(view.Players) != 1 || view.Players[0].ID != 2 {
		t.Fatal("English command was refused")
	}
}

func TestHelpUsesEnglishCommandsAndPortugueseText(t *testing.T) {
	help := RenderHelpLang(i18n.PT, "ExampleBot")
	for _, want := range []string{"/help", "/newgame", "/settings", "Comandos", "Em grupos"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help missing %s", want)
		}
	}
	for _, forbidden := range []string{"/ajuda", "/novo", "/config"} {
		if strings.Contains(help, forbidden) {
			t.Fatalf("help still exposes %s", forbidden)
		}
	}
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
