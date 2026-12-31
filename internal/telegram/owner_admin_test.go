package telegram

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

// The configured bot owner (OWNER_ID) administers every group as if they
// were a group admin, even as a plain member: /settings opens, the
// ranking-system switch applies, /reset and /importranking pass the
// admin gate. A plain member who is not the owner stays locked out, and
// without OWNER_ID the same user is locked out too.
func TestOwnerIDActsAsGroupAdmin(t *testing.T) {
	h := newTestHarness()
	ctx := t.Context()
	chatID := int64(-2001)
	ownerID := int64(777)
	h.api.ChatMembers[ownerID] = &telego.ChatMemberMember{Status: telego.MemberStatusMember}

	settings := func() string {
		h.cmdHandler.HandleMessage(ctx, &telego.Message{
			Chat: telego.Chat{ID: chatID, Type: "supergroup"},
			From: &telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"},
			Text: "/settings@unokamikaze",
		})
		return h.api.SentMessages[len(h.api.SentMessages)-1].Text
	}

	// Without OWNER_ID configured, the plain member is refused.
	if got := settings(); !strings.Contains(got, "Somente administradores ou quem adicionou o bot") {
		t.Fatalf("without OWNER_ID expected refusal, got: %s", got)
	}

	h.bot.SetOwnerID(ownerID)

	if got := settings(); !strings.Contains(got, "Configuração do Grupo") {
		t.Fatalf("owner should open /settings as admin, got: %s", got)
	}

	// Ranking-system switch (confirmation flow) applies for the owner.
	for _, data := range []string{"cfg_rank_legacy_%d", "cfg_rankok_legacy_%d"} {
		h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
			ID:      "cb_owner_rank",
			From:    telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"},
			Message: &telego.Message{Chat: telego.Chat{ID: chatID}, MessageID: 100},
			Data:    fmt.Sprintf(data, chatID),
		})
	}
	cfg, _ := h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if cfg.RankingSystem != groups.Legacy {
		t.Fatalf("owner ranking switch did not apply: %+v", cfg)
	}

	// /reset passes the admin gate for the owner.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: ownerID, FirstName: "Gabriel"},
		Text: "/reset@unokamikaze",
	})
	if got := h.api.SentMessages[len(h.api.SentMessages)-1].Text; strings.Contains(got, "Apenas o responsável") {
		t.Fatalf("owner /reset refused: %s", got)
	}

	// Admin checks answer true for the owner without asking Telegram,
	// and stay false for other plain members.
	if !h.cmdHandler.isChatAdmin(ctx, uno.PlayerID(ownerID), game.ChatID(chatID)) {
		t.Fatal("command handler should treat owner as chat admin")
	}
	if !h.cbHandler.isChatAdmin(ctx, ownerID, chatID) {
		t.Fatal("callback handler should treat owner as chat admin")
	}
	otherID := int64(888)
	h.api.ChatMembers[otherID] = &telego.ChatMemberMember{Status: telego.MemberStatusMember}
	if h.cmdHandler.isChatAdmin(ctx, uno.PlayerID(otherID), game.ChatID(chatID)) {
		t.Fatal("plain member must not count as chat admin")
	}
	if ok, err := checkGroupAdmin(ctx, h.api, chatID, ownerID, ownerID); err != nil || !ok {
		t.Fatalf("checkGroupAdmin(owner) = %v, %v; want true, nil", ok, err)
	}
	if ok, err := checkGroupAdmin(ctx, h.api, chatID, otherID, ownerID); err != nil || ok {
		t.Fatalf("checkGroupAdmin(member) = %v, %v; want false, nil", ok, err)
	}
	if ok, err := checkGroupAdmin(ctx, h.api, chatID, ownerID, 0); err != nil || ok {
		t.Fatalf("checkGroupAdmin without OWNER_ID = %v, %v; want false, nil", ok, err)
	}
}
