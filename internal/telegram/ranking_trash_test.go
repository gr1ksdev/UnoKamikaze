package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/mymmrac/telego"
)

// Gabriel, 2026-12-29: an icon-only trash button under the ranking
// message; pressing it deletes the ranking and the command that asked
// for it. Only whoever requested it (the winner, after a match) or a
// chat admin may press it.

func trashCallback(api *mockBotAPI, fromID int64, chat telego.Chat, rankingID int, data string) *Bot {
	svc, _ := game.NewService()
	b := newTestBot(api, svc, nil, nil, 0, nil)
	b.cbHandler.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID:      "cb-trash",
		From:    telego.User{ID: fromID, FirstName: "Senzu", LanguageCode: "pt-br"},
		Message: &telego.Message{MessageID: rankingID, Chat: chat},
		Data:    data,
	})
	return b
}

func deletedIDs(api *mockBotAPI) []int {
	var ids []int
	for _, d := range api.DeletedMessages {
		ids = append(ids, d.MessageID)
	}
	return ids
}

func TestRankingTrashDeletesRankingAndCommand(t *testing.T) {
	api := newMockBotAPI()
	chat := telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos do Uno"}
	trashCallback(api, 2, chat, 50, "rankdel_2_49")
	ids := deletedIDs(api)
	if len(ids) != 2 || ids[0] != 49 || ids[1] != 50 {
		t.Fatalf("deleted = %v, want command 49 then ranking 50", ids)
	}
}

func TestRankingTrashPostMatchDeletesOnlyRanking(t *testing.T) {
	api := newMockBotAPI()
	chat := telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos do Uno"}
	// No command requested the post-match ranking: command id is 0 and
	// the owner is the winner.
	trashCallback(api, 2, chat, 50, "rankdel_2_0")
	ids := deletedIDs(api)
	if len(ids) != 1 || ids[0] != 50 {
		t.Fatalf("deleted = %v, want only ranking 50", ids)
	}
}

func TestRankingTrashRefusesStrangers(t *testing.T) {
	api := newMockBotAPI()
	chat := telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos do Uno"}
	trashCallback(api, 9, chat, 50, "rankdel_2_49")
	if len(api.DeletedMessages) != 0 {
		t.Fatalf("stranger deleted messages: %+v", api.DeletedMessages)
	}
	if len(api.AnsweredCallbacks) != 1 ||
		!strings.Contains(api.AnsweredCallbacks[0].Text, "Só quem chamou o ranking") {
		t.Fatalf("refusal toast missing: %+v", api.AnsweredCallbacks)
	}
}

func TestRankingTrashAllowsAdmin(t *testing.T) {
	api := newMockBotAPI()
	api.ChatMembers[9] = &telego.ChatMemberAdministrator{Status: telego.MemberStatusAdministrator}
	chat := telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos do Uno"}
	trashCallback(api, 9, chat, 50, "rankdel_2_49")
	ids := deletedIDs(api)
	if len(ids) != 2 || ids[0] != 49 || ids[1] != 50 {
		t.Fatalf("admin deleted = %v, want command 49 then ranking 50", ids)
	}
}

func TestGroupRankingCarriesTrashButton(t *testing.T) {
	api := newMockBotAPI()
	b := rankingStatsBot(api, sampleMonthlyStats())
	b.cmdHandler.HandleMessage(context.Background(), &telego.Message{
		MessageID: 49,
		Chat:      telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos do Uno"},
		From:      &telego.User{ID: 2, FirstName: "Senzu", LanguageCode: "pt-br"},
		Text:      "/ranking@unokamikaze",
	})
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("rich=%d, want 1", len(api.SentRichMessages))
	}
	markup, _ := api.SentRichMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if markup == nil || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
		t.Fatalf("group ranking keyboard: %+v", markup)
	}
	btn := markup.InlineKeyboard[0][0]
	if btn.Text != "🗑️" || btn.CallbackData != "rankdel_2_49" || btn.Style != telego.ButtonStyleDanger {
		t.Fatalf("trash button = %+v, want danger style", btn)
	}
}

func TestGroupStatsSubtitleHasNoGroupLabel(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.PT, i18n.EN, i18n.ES, i18n.RU} {
		got := groupStatsSubtitle(lang, 2, "Amigos do Uno")
		if !strings.HasSuffix(got, " · Amigos do Uno") {
			t.Fatalf("%s subtitle = %q", lang, got)
		}
		for _, label := range []string{"Grupo:", "Group:", "Группа:"} {
			if strings.Contains(got, label) {
				t.Fatalf("%s subtitle still has label %q: %q", lang, label, got)
			}
		}
	}
}
