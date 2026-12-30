package telegram

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/mymmrac/telego"
)

// Precedence at game creation: explicit group choice wins, inherit follows
// the global default, and an unavailable global value falls back to on.
func TestSwapHandsPrecedenceAtCreation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		setting groups.SwapHandsSetting
		global  bool
		err     error
		want    bool
	}{
		{"inherit global on", groups.SwapInherit, true, nil, true},
		{"inherit global off", groups.SwapInherit, false, nil, false},
		{"group on beats global off", groups.SwapOn, false, nil, true},
		{"group off beats global on", groups.SwapOff, true, nil, false},
		{"global unavailable falls back on", groups.SwapInherit, false, errors.New("offline"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestHarness()
			ctx := t.Context()
			chatID := int64(-2001)
			cfg := groups.Defaults(chatID)
			cfg.SwapHands = tt.setting
			h.groupRepo.configs[chatID] = cfg
			h.groupRepo.globalSwapOn = tt.global
			h.groupRepo.globalErr = tt.err

			h.cmdHandler.HandleMessage(ctx, &telego.Message{
				Chat: telego.Chat{ID: chatID, Type: "supergroup"},
				From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Player"},
				Text: "/newgame@unokamikaze",
			})
			summary, err := h.svc.FindChatGame(ctx, game.ChatID(chatID))
			if err != nil {
				t.Fatal(err)
			}
			view, err := h.svc.PublicView(ctx, summary.GameID)
			if err != nil {
				t.Fatal(err)
			}
			if view.Rules.AllowSwapHands != tt.want {
				t.Fatalf("AllowSwapHands=%v, want %v", view.Rules.AllowSwapHands, tt.want)
			}
		})
	}
}

// The x1 duel follows the group where it happens.
func TestSwapHandsX1FollowsGroup(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	chatID := int64(-2002)
	cfg := groups.Defaults(chatID)
	cfg.SwapHands = groups.SwapOff
	h.groupRepo.configs[chatID] = cfg

	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup", Title: "Grupo"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Player"},
		Text: "/x1new@unokamikaze",
	})
	summary, err := h.svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatal(err)
	}
	view, err := h.svc.PublicView(ctx, summary.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Kind != game.KindX1 || view.Rules.AllowSwapHands {
		t.Fatalf("x1 should follow group off: kind=%v swap=%v", view.Kind, view.Rules.AllowSwapHands)
	}
}

// Changing the setting never touches a game that already exists.
func TestSwapHandsChangeDoesNotTouchRunningGame(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	chatID := int64(-2003)
	h.api.ChatMembers[10] = &telego.ChatMemberAdministrator{Status: telego.MemberStatusAdministrator}
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Admin"},
		Text: "/newgame@unokamikaze",
	})
	summary, err := h.svc.FindChatGame(ctx, game.ChatID(chatID))
	if err != nil {
		t.Fatal(err)
	}
	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_swap_off",
		From:    telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Admin"},
		Message: &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, MessageID: 99},
		Data:    fmt.Sprintf("cfg_swap_off_%d", chatID),
	})
	cfg, _ := h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if cfg.SwapHands != groups.SwapOff {
		t.Fatalf("setting not stored: %+v", cfg)
	}
	view, _ := h.svc.PublicView(ctx, summary.GameID)
	if !view.Rules.AllowSwapHands {
		t.Fatal("running game lost the swap card after config change")
	}
}

// /settings swap buttons respect CanConfigure: an ordinary member cannot
// change the setting, an admin can, and the panel shows the effective state.
func TestSwapHandsSettingsPermission(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	chatID := int64(-2004)
	h.groupRepo.globalSwapOn = false
	h.api.ChatMembers[10] = &telego.ChatMemberAdministrator{Status: telego.MemberStatusAdministrator}
	h.api.ChatMembers[11] = &telego.ChatMemberMember{Status: telego.MemberStatusMember}

	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Admin"},
		Text: "/settings@unokamikaze",
	})
	if got := h.api.LastSentMessage(); !strings.Contains(got, "herdado do global (desligada)") {
		t.Fatalf("settings should show inherited effective state: %s", got)
	}

	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_member",
		From:    telego.User{LanguageCode: "pt-br", ID: 11, FirstName: "Member"},
		Message: &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, MessageID: 99},
		Data:    fmt.Sprintf("cfg_swap_on_%d", chatID),
	})
	cfg, _ := h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if cfg.SwapHands == groups.SwapOn {
		t.Fatal("ordinary member changed the swap setting")
	}

	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_admin",
		From:    telego.User{LanguageCode: "pt-br", ID: 10, FirstName: "Admin"},
		Message: &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, MessageID: 99},
		Data:    fmt.Sprintf("cfg_swap_on_%d", chatID),
	})
	cfg, _ = h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if cfg.SwapHands != groups.SwapOn {
		t.Fatalf("admin could not change the swap setting: %+v", cfg)
	}
	if len(h.api.EditedMessages) == 0 {
		t.Fatal("expected edited settings message")
	}
	edited := h.api.EditedMessages[len(h.api.EditedMessages)-1]
	if !strings.Contains(edited.Text, "ligada neste grupo") {
		t.Fatalf("edited panel should show group-on state: %s", edited.Text)
	}
}

// /swap is owner-only and private-only: without OWNER_ID, or for anyone
// else, it is silent and changes nothing.
func TestSwapGlobalOwnerOnly(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	ownerID := int64(777)
	private := telego.Chat{ID: ownerID, Type: "private"}

	// No owner configured: even the future owner gets silence.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: private, From: &telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"}, Text: "/swap off",
	})
	if len(h.api.SentMessages) != 0 || !h.groupRepo.globalSwapOn {
		t.Fatal("/swap answered or changed state without OWNER_ID")
	}

	h.bot.SetOwnerID(ownerID)

	// Non-owner in private: silent, no change.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: 888, Type: "private"}, From: &telego.User{LanguageCode: "pt-br", ID: 888, FirstName: "Outro"}, Text: "/swap off",
	})
	if len(h.api.SentMessages) != 0 || !h.groupRepo.globalSwapOn {
		t.Fatal("non-owner /swap answered or changed state")
	}

	// Owner in a group: ignored (private only).
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: -2005, Type: "supergroup"}, From: &telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"}, Text: "/swap@unokamikaze off",
	})
	if !h.groupRepo.globalSwapOn {
		t.Fatal("group /swap changed the global default")
	}

	// Owner in private: panel shows state and buttons.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: private, From: &telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"}, Text: "/swap",
	})
	if got := h.api.LastSentMessage(); !strings.Contains(got, "padrão global") || !strings.Contains(got, "<b>ligada</b>") {
		t.Fatalf("owner panel missing state: %s", got)
	}

	// Owner turns it off by argument, then back on by button.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: private, From: &telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"}, Text: "/swap off",
	})
	if h.groupRepo.globalSwapOn {
		t.Fatal("/swap off did not change the global default")
	}
	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_gswap_on",
		From:    telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"},
		Message: &telego.Message{Chat: private, MessageID: 50},
		Data:    "gswap_on",
	})
	if !h.groupRepo.globalSwapOn {
		t.Fatal("gswap_on button did not change the global default")
	}

	// Non-owner pressing a stale global button: refused, no change.
	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_gswap_evil",
		From:    telego.User{LanguageCode: "pt-br", ID: 888, FirstName: "Outro"},
		Message: &telego.Message{Chat: telego.Chat{ID: 888, Type: "private"}, MessageID: 51},
		Data:    "gswap_off",
	})
	if !h.groupRepo.globalSwapOn {
		t.Fatal("non-owner global button changed state")
	}
}
