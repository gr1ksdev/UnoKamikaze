package telegram

import (
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/mymmrac/telego"
)

func memberUpdate(chatID int64, oldStatus, newStatus string) *telego.ChatMemberUpdated {
	member := func(status string) telego.ChatMember {
		switch status {
		case telego.MemberStatusAdministrator:
			return &telego.ChatMemberAdministrator{Status: status}
		case telego.MemberStatusLeft:
			return &telego.ChatMemberLeft{Status: status}
		case telego.MemberStatusBanned:
			return &telego.ChatMemberBanned{Status: status}
		default:
			return &telego.ChatMemberMember{Status: status}
		}
	}
	return &telego.ChatMemberUpdated{
		Chat:          telego.Chat{ID: chatID, Type: "supergroup", Title: "Grupo UNO"},
		From:          telego.User{LanguageCode: "pt-br", ID: 100, FirstName: "Admin"},
		OldChatMember: member(oldStatus),
		NewChatMember: member(newStatus),
	}
}

func TestGroupWelcomeMessage(t *testing.T) {
	r := NewRenderer(nil)
	text := r.RenderGroupWelcome(i18n.PT, groups.Defaults(-1))
	want := "🎮 <b>Cheguei pra jogar!</b>\n" +
		"Regras da Casa · ranking por colocação\n" +
		"/newgame pra abrir uma partida · /settings pra personalizar o grupo"
	if text != want {
		t.Fatalf("welcome = %q, want %q", text, want)
	}
	if strings.Contains(text, "UnoKamikaze") || strings.Contains(strings.ToLower(text), "caseiro") {
		t.Fatalf("welcome still carries old names: %q", text)
	}
	legacy := groups.Defaults(-1)
	legacy.RankingSystem = groups.Legacy
	if got := r.RenderGroupWelcome(i18n.PT, legacy); !strings.Contains(got, "ranking por vitória") {
		t.Fatalf("legacy welcome should name its ranking: %q", got)
	}
}

// No player-visible string may carry the old mode name. The welcome and the
// help are the surfaces that name the mode; settings/lobby never did.
func TestNoVisibleCaseiroName(t *testing.T) {
	r := NewRenderer(nil)
	surfaces := map[string]string{
		"welcome": r.RenderGroupWelcome(i18n.PT, groups.Defaults(-1)),
		"help":    RenderHelpLang(i18n.PT, "unokamikaze"),
		"config":  r.RenderGroupConfig(i18n.PT, groups.Defaults(-1), true),
	}
	for name, text := range surfaces {
		if strings.Contains(strings.ToLower(text), "caseiro") {
			t.Fatalf("%s still says Caseiro: %q", name, text)
		}
	}
}

func TestBotRemovedDeletesGroupDataAndDiscardsGame(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	chatID := int64(-3001)

	// Bot joins, a game opens, then the bot is removed.
	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(chatID, telego.MemberStatusLeft, telego.MemberStatusMember))
	if _, ok := h.groupRepo.configs[chatID]; !ok {
		t.Fatal("join should create the group config")
	}
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Player"},
		Text: "/newgame@unokamikaze",
	})
	if _, err := h.svc.FindChatGame(ctx, game.ChatID(chatID)); err != nil {
		t.Fatalf("game should exist before removal: %v", err)
	}

	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(chatID, telego.MemberStatusMember, telego.MemberStatusLeft))

	if _, ok := h.groupRepo.configs[chatID]; ok {
		t.Fatal("removal should delete the group config")
	}
	if len(h.groupRepo.deletedChats) != 1 || h.groupRepo.deletedChats[0] != chatID {
		t.Fatalf("cleanup not called once for the group: %v", h.groupRepo.deletedChats)
	}
	if _, err := h.svc.FindChatGame(ctx, game.ChatID(chatID)); err == nil {
		t.Fatal("removal should discard the active game")
	}

	// Removing again is idempotent: no panic, config stays gone.
	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(chatID, telego.MemberStatusMember, telego.MemberStatusBanned))
	if _, ok := h.groupRepo.configs[chatID]; ok {
		t.Fatal("second removal recreated the group config")
	}

	// A late command queued from before the removal must not recreate the
	// group row through title/user observation.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "Grupo UNO"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Player"},
		Text: "/newgame@unokamikaze",
	})
	if _, ok := h.groupRepo.configs[chatID]; ok {
		t.Fatal("late command recreated the removed group's config")
	}

	// Rejoining starts clean: config recreated and welcome sent again.
	before := len(h.api.SentMessages)
	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(chatID, telego.MemberStatusLeft, telego.MemberStatusMember))
	if _, ok := h.groupRepo.configs[chatID]; !ok {
		t.Fatal("rejoin should recreate the group config")
	}
	if len(h.api.SentMessages) <= before ||
		!strings.Contains(h.api.SentMessages[len(h.api.SentMessages)-1].Text, "Cheguei pra jogar!") {
		t.Fatal("rejoin should send the welcome message again")
	}
}

func TestBotDemotionDeletesNothing(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	chatID := int64(-3002)

	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(chatID, telego.MemberStatusLeft, telego.MemberStatusAdministrator))
	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(chatID, telego.MemberStatusAdministrator, telego.MemberStatusMember))

	if _, ok := h.groupRepo.configs[chatID]; !ok {
		t.Fatal("demotion must not delete the group config")
	}
	if len(h.groupRepo.deletedChats) != 0 {
		t.Fatalf("demotion triggered cleanup: %v", h.groupRepo.deletedChats)
	}
}

func TestSupergroupMigrationMovesGroupDataAndGame(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	oldID, newID := int64(-3003), int64(-1003003)

	h.cmdHandler.HandleMyChatMember(ctx, memberUpdate(oldID, telego.MemberStatusLeft, telego.MemberStatusMember))
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: oldID, Type: "group"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Player"},
		Text: "/newgame@unokamikaze",
	})
	summary, err := h.svc.FindChatGame(ctx, game.ChatID(oldID))
	if err != nil {
		t.Fatal(err)
	}

	// Service message in the old group, then the twin in the supergroup.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat:            telego.Chat{ID: oldID, Type: "group"},
		MigrateToChatID: newID,
	})
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat:              telego.Chat{ID: newID, Type: "supergroup"},
		MigrateFromChatID: oldID,
	})

	if _, ok := h.groupRepo.configs[oldID]; ok {
		t.Fatal("old chat config should have moved")
	}
	if _, ok := h.groupRepo.configs[newID]; !ok {
		t.Fatal("config should live under the new chat id")
	}
	if len(h.groupRepo.deletedChats) != 0 {
		t.Fatalf("migration must not delete: %v", h.groupRepo.deletedChats)
	}
	moved, err := h.svc.FindChatGame(ctx, game.ChatID(newID))
	if err != nil {
		t.Fatalf("active game should survive migration: %v", err)
	}
	if moved.GameID != summary.GameID {
		t.Fatalf("migrated game = %s, want %s", moved.GameID, summary.GameID)
	}
	if _, err := h.svc.FindChatGame(ctx, game.ChatID(oldID)); err == nil {
		t.Fatal("old chat should have no game after migration")
	}
}
