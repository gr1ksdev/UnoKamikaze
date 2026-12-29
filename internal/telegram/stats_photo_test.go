package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/mymmrac/telego"
)

// /stats fused into /ranking on 2026-12-29: the alias answers with the same
// table + folded statistics, and stays out of every menu and help list.

func rankingStatsBot(api *mockBotAPI, stats ranking.MonthlyPlayerStats) *Bot {
	svc, _ := game.NewService()
	b := newTestBot(api, svc, nil, nil, 0, nil)
	b.SetRankingService(&ranking.Service{Repository: &mockPrivateRankingRepo{
		onListGroup: func(_ context.Context, _ int64, _ time.Time) (ranking.GroupRanking, error) {
			return sampleGroupRanking(), nil
		},
		onMonthlyStats: func(_ context.Context, chatID, userID int64, system groups.RankingSystem, _ time.Time) (ranking.MonthlyPlayerStats, error) {
			stats.System = system
			return stats, nil
		},
	}})
	return b
}

func sampleMonthlyStats() ranking.MonthlyPlayerStats {
	return ranking.MonthlyPlayerStats{
		Games: 47, Wins: 18, LastPlaces: 4, CurrentStreak: 5, BestStreak: 9,
		Score: 12840, PositionSum: 108,
	}
}

func sendGroupCommand(b *Bot, text string) {
	b.cmdHandler.HandleMessage(context.Background(), &telego.Message{
		Chat: telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos do Uno"},
		From: &telego.User{ID: 2, FirstName: "Senzu", LanguageCode: "pt-br"},
		Text: text,
	})
}

func TestStatsAliasAnswersLikeRanking(t *testing.T) {
	for _, text := range []string{"/ranking@unokamikaze", "/stats@unokamikaze"} {
		api := newMockBotAPI()
		sendGroupCommand(rankingStatsBot(api, sampleMonthlyStats()), text)
		if len(api.SentRichMessages) != 1 || len(api.SentPhotos) != 0 || len(api.SentMessages) != 0 {
			t.Fatalf("%s: rich=%d photos=%d text=%d", text,
				len(api.SentRichMessages), len(api.SentPhotos), len(api.SentMessages))
		}
		html := api.SentRichMessages[0].RichMessage.HTML
		for _, want := range []string{"🏆 Ranking de dezembro", "<details>", "📊 Minhas estatísticas", `tg://photo?id=stats`} {
			if !strings.Contains(html, want) {
				t.Fatalf("%s missing %q: %s", text, want, html)
			}
		}
		if len(api.SentRichMessages[0].RichMessage.Media) != 1 {
			t.Fatalf("%s: card media missing", text)
		}
	}
}

func TestStatsOutOfMenusAndHelp(t *testing.T) {
	for _, lang := range i18n.All {
		for _, list := range [][]telego.BotCommand{commandList(lang), privateCommandList(lang)} {
			for _, cmd := range list {
				if cmd.Command == "stats" {
					t.Fatalf("%s menu still lists /stats", lang)
				}
			}
		}
		if strings.Contains(renderHelpRich(lang, "unokamikaze"), "/stats") ||
			strings.Contains(renderCommandsRich(lang, "unokamikaze"), "/stats") {
			t.Fatalf("%s help still lists /stats", lang)
		}
	}
	// The alias still resolves, silently.
	if id, ok := resolveCommand("stats"); !ok || id != cmdStats {
		t.Fatal("/stats alias must keep resolving")
	}
}

func TestRankingCardCacheReusesFileID(t *testing.T) {
	api := newMockBotAPI()
	api.RichPhotoFileID = "card-file-id"
	b := rankingStatsBot(api, sampleMonthlyStats())

	sendGroupCommand(b, "/ranking@unokamikaze")
	first := api.SentRichMessages[0].RichMessage.Media[0].Media.(*telego.InputMediaPhoto)
	if first.Media.FileID != "" || first.Media.File == nil {
		t.Fatalf("first send must upload: %+v", first.Media)
	}
	sendGroupCommand(b, "/ranking@unokamikaze")
	second := api.SentRichMessages[1].RichMessage.Media[0].Media.(*telego.InputMediaPhoto)
	if second.Media.FileID != "card-file-id" {
		t.Fatalf("second send must reuse file_id, got %+v", second.Media)
	}
}

func TestRankingCardStaleFileIDRetriesWithUpload(t *testing.T) {
	api := newMockBotAPI()
	api.RichPhotoFileID = "card-file-id"
	b := rankingStatsBot(api, sampleMonthlyStats())
	sendGroupCommand(b, "/ranking@unokamikaze")

	// Telegram forgot the cached file: first attempt fails, fresh upload wins.
	api.SendRichMessageErrs = []error{errors.New("wrong file_id")}
	sendGroupCommand(b, "/ranking@unokamikaze")
	if len(api.SentRichMessages) != 3 {
		t.Fatalf("expected failed attempt + retry, got %d sends", len(api.SentRichMessages))
	}
	retry := api.SentRichMessages[2].RichMessage.Media[0].Media.(*telego.InputMediaPhoto)
	if retry.Media.FileID != "" || retry.Media.File == nil {
		t.Fatalf("retry must upload fresh bytes: %+v", retry.Media)
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("no text fallback expected: %+v", api.SentMessages)
	}
}

func TestRankingRichFailureFallsBackWithStatsText(t *testing.T) {
	api := newMockBotAPI()
	api.SendRichMessageErr = errors.New("rich rejected")
	sendGroupCommand(rankingStatsBot(api, sampleMonthlyStats()), "/ranking@unokamikaze")
	if len(api.SentMessages) != 1 {
		t.Fatalf("expected one text fallback: %+v", api.SentMessages)
	}
	text := api.SentMessages[0].Text
	for _, want := range []string{"🥇 Freddy", "📊 Minhas estatísticas", "Pontos no Mês", "44,0", "Partidas", "47"} {
		if !strings.Contains(text, want) {
			t.Fatalf("fallback missing %q: %s", want, text)
		}
	}
}

func TestRankingStatItemsBothModes(t *testing.T) {
	stats := sampleMonthlyStats()
	stats.System = groups.Updated
	items := rankingStatItems(i18n.PT, stats, stats.Score)
	want := []string{"128,4", "47", "18", "2,7", "2,3", "5", "4x"}
	for i, w := range want {
		if items[i].Value != w {
			t.Errorf("placement box %d = %q, want %q", i, items[i].Value, w)
		}
	}
	stats.System = groups.Legacy
	stats.Score = 3500
	stats.LastPlaces = 12
	items = rankingStatItems(i18n.PT, stats, stats.Score)
	want = []string{"35", "47", "18", "74%", "9", "5", "12x"}
	for i, w := range want {
		if items[i].Value != w {
			t.Errorf("victory box %d = %q, want %q", i, items[i].Value, w)
		}
	}
	// Zero games never divide by zero or invent numbers.
	items = rankingStatItems(i18n.EN, ranking.MonthlyPlayerStats{System: groups.Updated}, 0)
	if items[3].Value != "0.0" || items[4].Value != "0.0" {
		t.Errorf("empty stats boxes: %+v", items)
	}
}

func TestRankingAndStatsRoutedToReadQueue(t *testing.T) {
	for _, text := range []string{"/ranking@unokamikaze", "/stats@unokamikaze"} {
		api := newMockBotAPI()
		b := rankingStatsBot(api, sampleMonthlyStats())
		b.dispatcher = NewDispatcher(b.cmdHandler.logger, func(context.Context, *telego.InlineQuery) {})
		defer b.dispatcher.Stop(time.Second)
		b.submitUpdate(context.Background(), telego.Update{UpdateID: 1, Message: &telego.Message{
			Chat: telego.Chat{ID: -100, Type: "supergroup", Title: "Amigos"},
			From: &telego.User{ID: 2, FirstName: "Senzu", LanguageCode: "pt-br"},
			Text: text,
		}})
		deadline := time.Now().Add(15 * time.Second)
		sent := 0
		for time.Now().Before(deadline) {
			api.mu.Lock()
			sent = len(api.SentRichMessages)
			api.mu.Unlock()
			if sent > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if sent != 1 {
			t.Fatalf("%s did not answer via read queue", text)
		}
	}
}

func TestGroupStatsSubtitleHasNoMedalEmoji(t *testing.T) {
	for _, rank := range []int{1, 2, 3, 4} {
		got := groupStatsSubtitle(i18n.PT, rank, "Amigos do Uno")
		for _, emoji := range []string{"🥇", "🥈", "🥉"} {
			if strings.Contains(got, emoji) {
				t.Fatalf("rank %d subtitle still has medal emoji: %q", rank, got)
			}
		}
	}
	if got := groupStatsSubtitle(i18n.PT, 2, "Amigos do Uno"); got != "2º lugar · Grupo: Amigos do Uno" {
		t.Fatalf("subtitle = %q", got)
	}
}
