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
	"github.com/mymmrac/telego"
)

// Gabriel's 2026-12-29 report: with both systems the private ranking showed
// two "Minhas estatísticas" blocks and card points (8) contradicting the
// table total (38, imports included). Now: one mode at a time, switch
// buttons editing the same message, card points = table total.

func rankingModeBot(api *mockBotAPI) *Bot {
	svc, _ := game.NewService()
	b := newTestBot(api, svc, nil, nil, 0, nil)
	b.SetRankingService(&ranking.Service{Repository: &mockPrivateRankingRepo{
		onListUser: func(_ context.Context, userID int64, _ time.Time) (ranking.UserMonthlyRankings, error) {
			return ranking.UserMonthlyRankings{
				UserID:    userID,
				MonthName: "Dezembro",
				Updated: &ranking.UserMonthlyRankingSection{
					System:     groups.Updated,
					Entries:    []ranking.UserGroupRankingEntry{{ChatID: -1, GroupName: "᯽UNO᯽", ScoreUnits: 17000}},
					TotalScore: 17000,
				},
				Legacy: &ranking.UserMonthlyRankingSection{
					System:     groups.Legacy,
					Entries:    []ranking.UserGroupRankingEntry{{ChatID: -2, GroupName: "Uno teste", ScoreUnits: 3800}},
					TotalScore: 3800,
				},
			}, nil
		},
		onMonthlyStats: func(_ context.Context, _, _ int64, system groups.RankingSystem, _ time.Time) (ranking.MonthlyPlayerStats, error) {
			if system == groups.Legacy {
				// 8 real points in 22 games; the other 30 table points
				// are a legacy import with no games behind it.
				return ranking.MonthlyPlayerStats{
					System: system, Games: 22, Wins: 8, Score: 800,
					LastPlaces: 14, CurrentStreak: 1, BestStreak: 3, PositionSum: 60,
				}, nil
			}
			return ranking.MonthlyPlayerStats{
				System: system, Games: 10, Wins: 4, Score: 17000,
				LastPlaces: 2, CurrentStreak: 2, BestStreak: 4, PositionSum: 25,
			}, nil
		},
	}})
	return b
}

func TestPrivateRankingDefaultsToMostPlayedAndSwitchesByEdit(t *testing.T) {
	api := newMockBotAPI()
	b := rankingModeBot(api)
	sendPrivateRanking(b)

	if len(api.SentRichMessages) != 1 {
		t.Fatalf("rich=%d, want 1", len(api.SentRichMessages))
	}
	html := api.SentRichMessages[0].RichMessage.HTML
	// Legacy has more games (22 > 10), so it opens first, alone.
	if !strings.Contains(html, "🕹️ Vitória") || strings.Contains(html, "᯽UNO᯽") {
		t.Fatalf("default view should be legacy only: %s", html)
	}
	if strings.Count(html, "<details>") != 1 {
		t.Fatalf("exactly one stats block expected: %s", html)
	}
	keyboard := api.SentRichMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup).InlineKeyboard
	buttons := keyboard[0]
	if buttons[0].Style != telego.ButtonStylePrimary || buttons[1].Style != telego.ButtonStyleSuccess {
		t.Fatalf("selected mode must be green, other blue: %+v", buttons)
	}

	// Switching edits the same message to Colocação.
	b.cbHandler.HandleCallback(context.Background(), &telego.CallbackQuery{
		ID:   "cb1",
		From: telego.User{ID: 777, FirstName: "Freddy", LanguageCode: "pt-br"},
		Message: &telego.Message{
			MessageID: 99,
			Chat:      telego.Chat{ID: 777, Type: "private"},
		},
		Data: buttons[0].CallbackData,
	})
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("switch must edit, not send: rich=%d", len(api.SentRichMessages))
	}
	if len(api.EditedMessages) != 1 || api.EditedMessages[0].MessageID != 99 {
		t.Fatalf("edited messages: %+v", api.EditedMessages)
	}
	edited := api.EditedMessages[0].RichMessage.HTML
	if !strings.Contains(edited, "⚡ Colocação") || strings.Contains(edited, "Uno teste") ||
		strings.Count(edited, "<details>") != 1 {
		t.Fatalf("edited view should be placement only, one block: %s", edited)
	}
	buttons = api.EditedMessages[0].ReplyMarkup.InlineKeyboard[0]
	if buttons[0].Style != telego.ButtonStyleSuccess || buttons[1].Style != telego.ButtonStylePrimary {
		t.Fatalf("button colors must follow the mode: %+v", buttons)
	}
	trash := api.EditedMessages[0].ReplyMarkup.InlineKeyboard[1]
	if len(trash) != 1 || trash[0].Text != "🗑️" || trash[0].CallbackData != "rankdel_777_42" {
		t.Fatalf("trash button must survive the mode switch: %+v", trash)
	}
}

func TestCardPointsMatchTableTotalWithImports(t *testing.T) {
	stats := ranking.MonthlyPlayerStats{
		System: groups.Legacy, Games: 22, Wins: 8, Score: 800,
		LastPlaces: 14, CurrentStreak: 1, BestStreak: 3,
	}
	items := rankingStatItems(i18n.PT, stats, 3800)
	if items[0].Value != "38" {
		t.Fatalf("card points = %q, want table total 38", items[0].Value)
	}
	// Per-game pace stays real-games only and is not invented from imports.
	placement := ranking.MonthlyPlayerStats{
		System: groups.Updated, Games: 10, Score: 1000, PositionSum: 25,
	}
	items = rankingStatItems(i18n.PT, placement, 17000)
	if items[0].Value != "170,0" || items[3].Value != "1,0" {
		t.Fatalf("points=%q per-game=%q, want 170,0 and real pace 1,0", items[0].Value, items[3].Value)
	}
}

func TestDefaultRankingSystem(t *testing.T) {
	both := map[groups.RankingSystem]*ranking.UserMonthlyRankingSection{
		groups.Updated: {}, groups.Legacy: {},
	}
	if got := defaultRankingSystem(both, map[groups.RankingSystem]ranking.MonthlyPlayerStats{
		groups.Updated: {Games: 5}, groups.Legacy: {Games: 5},
	}); got != groups.Updated {
		t.Fatalf("tie must open Colocação, got %v", got)
	}
	if got := defaultRankingSystem(map[groups.RankingSystem]*ranking.UserMonthlyRankingSection{
		groups.Legacy: {},
	}, nil); got != groups.Legacy {
		t.Fatalf("legacy-only must open Vitória, got %v", got)
	}
}
