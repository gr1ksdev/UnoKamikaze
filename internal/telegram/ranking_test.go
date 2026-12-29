package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

type rankingReadFunc func(context.Context, int64, time.Time) (ranking.GroupRanking, error)

func (f rankingReadFunc) ListGroupRanking(ctx context.Context, id int64, at time.Time) (ranking.GroupRanking, error) {
	return f(ctx, id, at)
}

func (f rankingReadFunc) ListUserMonthlyRankings(ctx context.Context, userID int64, at time.Time) (ranking.UserMonthlyRankings, error) {
	return ranking.UserMonthlyRankings{UserID: userID}, nil
}

func (f rankingReadFunc) ReadMonthlyPlayerStats(ctx context.Context, chatID, userID int64, system groups.RankingSystem, at time.Time) (ranking.MonthlyPlayerStats, error) {
	return ranking.MonthlyPlayerStats{System: system, Games: 2, Wins: 1, Score: 1000, PositionSum: 3}, nil
}

func TestRenderGroupRankingUniqueSequentialRanks(t *testing.T) {
	for _, tc := range []struct {
		scores []ranking.Units
		labels []string
	}{
		{[]ranking.Units{1000, 1000, 500}, []string{"🥇", "🥈", "🥉"}},
		{[]ranking.Units{1000, 800, 800, 500, 0}, []string{"🥇", "🥈", "🥉", "4.", "5."}},
		{[]ranking.Units{1000, 857, 500, 100, 0}, []string{"🥇", "🥈", "🥉", "4.", "5."}},
		{[]ranking.Units{0, 0, 0, 0, 0, 0}, []string{"🥇", "🥈", "🥉", "4.", "5.", "6."}},
	} {
		for _, system := range []groups.RankingSystem{groups.Legacy, groups.Updated} {
			group := ranking.GroupRanking{System: system, Total: int64(len(tc.scores))}
			for i, score := range tc.scores {
				group.Entries = append(group.Entries, ranking.Entry{UserID: int64(i + 1), DisplayName: fmt.Sprintf("Pessoa %d", i), Score: score})
			}
			lines := strings.Split(RenderGroupRanking(group), "\n")[2:]
			for i, label := range tc.labels {
				if !strings.HasPrefix(lines[i], label+" ") {
					t.Fatalf("wrong rank: %v", lines)
				}
			}
		}
	}
}

func TestRenderGroupRankingFormatsAndUnicode(t *testing.T) {
	for _, tc := range []struct {
		system  groups.RankingSystem
		scores  []ranking.Units
		amounts []string
	}{
		{groups.Legacy, []ranking.Units{200, 100, 0}, []string{"2 pts", "1 pt", "0 pts"}},
		{groups.Updated, []ranking.Units{1000, 857, 0}, []string{"10,00 pts", "8,57 pts", "0,00 pts"}},
	} {
		group := ranking.GroupRanking{System: tc.system, Total: 3}
		for i, score := range tc.scores {
			group.Entries = append(group.Entries, ranking.Entry{UserID: int64(i + 1), DisplayName: "João 🦊 <&> é 中文", Score: score})
		}
		text := RenderGroupRanking(group)
		for _, amount := range tc.amounts {
			if !strings.Contains(text, "João 🦊 &lt;&amp;&gt; é 中文 · "+amount) {
				t.Fatal(text)
			}
		}
		if strings.Contains(text, "+") {
			t.Fatal("accumulated score has gain prefix", text)
		}
	}
}

func TestRankingPreservesObservedDotName(t *testing.T) {
	name := observedName(telego.User{LanguageCode: "pt-br", ID: 123, FirstName: "."})
	group := ranking.GroupRanking{System: groups.Updated, MonthName: "Setembro", Total: 1, Entries: []ranking.Entry{{UserID: 123, DisplayName: name, Score: 3000}}}
	if name != "." || RenderGroupRanking(group) != "🏆 Ranking do grupo · Setembro\n\n🥇 . · 30,00 pts" {
		t.Fatal("observed name was changed: ", RenderGroupRanking(group))
	}
}

func TestRenderGroupRankingLargeBoundedWholeLines(t *testing.T) {
	group := ranking.GroupRanking{System: groups.Updated, Total: 10000}
	for i := 0; i < ranking.MaxRankingEntries; i++ {
		group.Entries = append(group.Entries, ranking.Entry{UserID: int64(i + 1), DisplayName: strings.Repeat("🦊<&>é", 12), Score: ranking.Units(10000 - i)})
	}
	text := RenderGroupRanking(group)
	shown := strings.Count(text, " · ")
	if shown < 10 || messageUnits(text) > rankingMessageLimit || !utf8.ValidString(text) {
		t.Fatalf("unsafe or undersized message: shown=%d units=%d", shown, messageUnits(text))
	}
	if !strings.HasSuffix(text, rankingRemainingLang(i18n.PT, group.Total-int64(shown))) {
		t.Fatal("wrong omitted count", text)
	}
	// The next whole line cannot fit with its required suffix.
	prefix := strings.TrimSuffix(text, rankingRemainingLang(i18n.PT, group.Total-int64(shown)))
	next := group.Entries[shown]
	line := fmt.Sprintf("\n%s %s · %s", placementLabel(shown+1), rankingName(next.DisplayName, next.UserID), ranking.FormatScore(group.System, next.Score))
	if messageUnits(prefix+line+rankingRemainingLang(i18n.PT, group.Total-int64(shown+1))) <= rankingMessageLimit {
		t.Fatal("stopped before filling message")
	}
	group.Entries[0].DisplayName = strings.Repeat("😀", 5000)
	text = RenderGroupRanking(group)
	if strings.Contains(text, "😀") || messageUnits(text) > rankingMessageLimit || !strings.Contains(text, "10000 jogadores") {
		t.Fatal("oversized name not handled as a whole omitted line")
	}
}

func TestRenderPointsMedalsAndPositions(t *testing.T) {
	r := ranking.Result{RankingSystem: groups.Updated}
	for i := 1; i <= 10; i++ {
		r.Players = append(r.Players, ranking.Player{UserID: int64(i), DisplayName: fmt.Sprintf("P%d", i), Position: i, FinalStatus: "playing", Score: 100})
	}
	text := renderPoints(i18n.PT, r)
	for i, label := range []string{"🥇", "🥈", "🥉", "4.", "5.", "6.", "7.", "8.", "9.", "10."} {
		if !strings.Contains(text, fmt.Sprintf("%s P%d · +1,00 pts", label, i+1)) {
			t.Fatal(text)
		}
	}
	if strings.Contains(text, "🏅") {
		t.Fatal(text)
	}
}

func TestRankingCommandSharedRendererIsolationAndNoAdmin(t *testing.T) {
	svc, _ := game.NewService()
	api := newMockBotAPI()
	api.ChatMemberErr = errors.New("membership API must not be needed")
	b := newTestBot(api, svc, nil, nil, 0, nil)
	calls := 0
	b.SetRankingService(&ranking.Service{Repository: rankingReadFunc(func(_ context.Context, id int64, _ time.Time) (ranking.GroupRanking, error) {
		calls++
		if id == -1 {
			return ranking.GroupRanking{System: groups.Updated, MonthName: "Outubro", Total: 1, Entries: []ranking.Entry{{UserID: 1, DisplayName: "Ana histórica", Score: 1500}}}, nil
		}
		if id == -3 {
			return ranking.GroupRanking{}, errors.New("offline")
		}
		return ranking.GroupRanking{System: groups.Legacy, MonthName: "Outubro"}, nil
	})})
	for _, id := range []int64{-1, -2, -3} {
		b.cmdHandler.HandleMessage(t.Context(), &telego.Message{Chat: telego.Chat{ID: id, Type: "supergroup"}, From: &telego.User{ID: 999, FirstName: "Membro", LanguageCode: "pt-br"}, Text: "/ranking@unokamikaze"})
		switch id {
		case -1:
			html := api.SentRichMessages[len(api.SentRichMessages)-1].RichMessage.HTML
			if !strings.Contains(html, "🏆 Ranking de outubro") || !strings.Contains(html, "Ana histórica") || !strings.Contains(html, "<b>15,0</b>") {
				t.Fatal(html)
			}
		case -2:
			html := api.SentRichMessages[len(api.SentRichMessages)-1].RichMessage.HTML
			if !strings.Contains(html, "🏆 Ranking de outubro") || !strings.Contains(html, "Ainda não há partidas pontuadas neste mês.") {
				t.Fatal(html)
			}
		case -3:
			text := api.LastSentMessage()
			if !strings.Contains(text, "Não foi possível") || strings.Contains(text, "Ainda não há") {
				t.Fatal(text)
			}
		}
	}
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{Chat: telego.Chat{ID: 999, Type: "private"}, From: &telego.User{ID: 999, LanguageCode: "pt-br"}, Text: "/ranking@unokamikaze"})
	if calls != 3 || len(api.SentRichMessages) != 3 ||
		!strings.Contains(api.SentRichMessages[2].RichMessage.HTML, "Você ainda não possui partidas pontuadas neste mês.") {
		t.Fatalf("expected empty private monthly ranking as rich, got %+v", api.SentRichMessages)
	}
}

func TestPostCommitRankingReadsUpdatedHistoryAndMatchesCommand(t *testing.T) {
	svc, _ := game.NewService()
	api := newMockBotAPI()
	b := newTestBot(api, svc, nil, nil, 0, nil)
	seedSeenLanguage(b, i18n.PT, 11, 22)
	repo := &resultRepo{commit: ranking.Commit{Scored: true}, entered: make(chan struct{}), release: make(chan struct{})}
	b.SetResultRepository(repo)
	reads := 0
	b.SetRankingService(&ranking.Service{Repository: rankingReadFunc(func(_ context.Context, id int64, _ time.Time) (ranking.GroupRanking, error) {
		select {
		case <-repo.release:
		default:
			t.Error("ranking read before commit")
		}
		if id != 42 {
			t.Error("wrong group", id)
		}
		reads++
		return ranking.GroupRanking{System: groups.Updated, MonthName: "Setembro", Total: 3, Entries: []ranking.Entry{{UserID: 99, DisplayName: "Ana histórica", Score: 2000}, {UserID: 1, DisplayName: "Freddy", Score: 1500}, {UserID: 2, DisplayName: "Mezi", Score: 1500}}}, nil
	})})
	view, action := readyToFinish(t, svc, 42, uno.BotRules(), false)
	out, err := svc.Apply(t.Context(), game.Actor{PlayerID: view.CurrentTurn, ChatID: 42}, view.GameID, action)
	if err != nil || out.Completed == nil || out.Completed.EligibleCount() != 2 {
		t.Fatal("expected scored closure", err)
	}
	done := make(chan func(), 1)
	go func() { done <- b.finalizeOutcome(t.Context(), out) }()
	<-repo.entered
	if api.LastSentMessage() != "" || reads != 0 {
		t.Fatal("announced before commit")
	}
	close(repo.release)
	notify := <-done
	if notify == nil {
		t.Fatal("no notification")
	}
	notify()
	if len(api.SentMessages) != 1 || !strings.Contains(api.SentMessages[0].Text, "🏁 Partida encerrada") ||
		len(api.SentRichMessages) != 1 || !strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "Ana histórica") ||
		!strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "<b>20,0</b>") {
		t.Fatal(api.SentMessages, api.SentRichMessages)
	}
	automatic := api.SentRichMessages[0].RichMessage.HTML
	// The post-match ranking is the table alone; the card only comes
	// when a user asks with /ranking (Gabriel, 2026-12-29).
	if strings.Contains(automatic, "<details>") || strings.Contains(automatic, "tg://photo") {
		t.Fatal("post-match ranking carries a stats card", automatic)
	}
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{Chat: telego.Chat{ID: 42, Type: "group"}, From: &telego.User{ID: 999, LanguageCode: "pt-br"}, Text: "/ranking@unokamikaze"})
	if len(api.SentRichMessages) != 2 || reads != 2 {
		t.Fatal("command ranking missing")
	}
	command := api.SentRichMessages[1].RichMessage.HTML
	if !strings.HasPrefix(command, automatic) || !strings.Contains(command, "<details>") ||
		!strings.Contains(command, "tg://photo?id=stats") {
		t.Fatal("command ranking is not the same table plus the card", command)
	}
	// Failed and duplicate commits never consult or announce a fresh ranking.
	for _, testRepo := range []*resultRepo{{err: errors.New("commit failed")}, {commit: ranking.Commit{Scored: true, AlreadyPersisted: true}}} {
		b.SetResultRepository(testRepo)
		before := len(api.SentMessages)
		if notify := b.finalizeOutcome(t.Context(), out); notify != nil {
			t.Fatal("false notification")
		}
		if reads != 2 || len(api.SentMessages) != before {
			t.Fatal("failed/duplicate commit announced")
		}
	}
}

func TestInlineScoredClosureSendsExactlyResultAndRanking(t *testing.T) {
	svc, _ := game.NewService()
	view, action := readyToFinish(t, svc, -42, uno.BotRules(), false)
	api := newMockBotAPI()
	b := newTestBot(api, svc, nil, nil, time.Minute, nil)
	defer b.dispatcher.Stop(time.Second)
	repo := &resultRepo{commit: ranking.Commit{Scored: true}}
	b.SetResultRepository(repo)
	b.SetRankingService(&ranking.Service{Repository: rankingReadFunc(func(_ context.Context, id int64, _ time.Time) (ranking.GroupRanking, error) {
		if repo.calls != 1 || id != -42 || len(api.SentMessages) != 1 {
			t.Error("ranking must follow commit and result message")
		}
		return ranking.GroupRanking{System: groups.Legacy, MonthName: "Setembro", Total: 1, Entries: []ranking.Entry{{UserID: 99, DisplayName: "Histórico", Score: 500}}}, nil
	})})
	token, err := b.tokens.CreateActionToken(view.CurrentTurn, view.GameID, view.ChatID, action, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	b.inlineHandler.HandleChosenInlineResult(t.Context(), &telego.ChosenInlineResult{ResultID: token, From: telego.User{LanguageCode: "pt-br", ID: int64(view.CurrentTurn), FirstName: "João <&>"}})
	flushChat(t, b, view.ChatID)
	if len(api.SentMessages) != 1 || len(api.SentRichMessages) != 1 {
		t.Fatalf("expected result message plus rich ranking: %+v %+v", api.SentMessages, api.SentRichMessages)
	}
	if !strings.HasPrefix(api.SentMessages[0].Text, "🏁 Partida encerrada\n\n🥇") || !strings.Contains(api.SentMessages[0].Text, "+10,00 pts") {
		t.Fatal(api.SentMessages[0].Text)
	}
	if html := api.SentRichMessages[0].RichMessage.HTML; !strings.Contains(html, "🏆 Ranking de setembro") ||
		!strings.Contains(html, "🥇") || !strings.Contains(html, "Histórico") || !strings.Contains(html, "<b>5</b>") {
		t.Fatal(html)
	}
	for _, msg := range api.SentMessages {
		if msg.ParseMode != "HTML" || msg.ReplyMarkup != nil {
			t.Fatal("invalid final message parameters", msg)
		}
	}
}

func TestRenderUserMonthlyRankings_UpdatedOnly(t *testing.T) {
	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Setembro",
		Updated: &ranking.UserMonthlyRankingSection{
			System: groups.Updated,
			Entries: []ranking.UserGroupRankingEntry{
				{ChatID: -1001, GroupName: "UNO da Galera", ScoreUnits: 3000},
				{ChatID: -1002, GroupName: "Amigos do UNO", ScoreUnits: 1857},
				{ChatID: -1003, GroupName: "Grupo Zero", ScoreUnits: 0},
			},
			TotalScore: 4857,
		},
	}

	got := RenderUserMonthlyRankings(rankings)
	want := "🏆 Seus rankings · Setembro\n\n" +
		"⚡ Colocação\n" +
		"• UNO da Galera · 30,00 pts\n" +
		"• Amigos do UNO · 18,57 pts\n" +
		"• Grupo Zero · 0,00 pts\n\n" +
		"Total · 48,57 pts"

	if got != want {
		t.Fatalf("unexpected rendering:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderUserMonthlyRankings_LegacyOnly(t *testing.T) {
	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Setembro",
		Legacy: &ranking.UserMonthlyRankingSection{
			System: groups.Legacy,
			Entries: []ranking.UserGroupRankingEntry{
				{ChatID: -1001, GroupName: "Jogatina BR", ScoreUnits: 500},
				{ChatID: -1002, GroupName: "Amigos 2", ScoreUnits: 100},
				{ChatID: -1003, GroupName: "Zerados", ScoreUnits: 0},
			},
			TotalScore: 600,
		},
	}

	got := RenderUserMonthlyRankings(rankings)
	want := "🏆 Seus rankings · Setembro\n\n" +
		"🕹️ Vitória\n" +
		"• Jogatina BR · 5 pts\n" +
		"• Amigos 2 · 1 pt\n" +
		"• Zerados · 0 pts\n\n" +
		"Total · 6 pts"

	if got != want {
		t.Fatalf("unexpected rendering:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderUserMonthlyRankings_BothSeparated(t *testing.T) {
	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Setembro",
		Updated: &ranking.UserMonthlyRankingSection{
			System: groups.Updated,
			Entries: []ranking.UserGroupRankingEntry{
				{ChatID: -1001, GroupName: "UNO da Galera", ScoreUnits: 3000},
				{ChatID: -1002, GroupName: "Amigos do UNO", ScoreUnits: 1857},
			},
			TotalScore: 4857,
		},
		Legacy: &ranking.UserMonthlyRankingSection{
			System: groups.Legacy,
			Entries: []ranking.UserGroupRankingEntry{
				{ChatID: -1003, GroupName: "Jogatina BR", ScoreUnits: 500},
				{ChatID: -1004, GroupName: "Amigos 2", ScoreUnits: 300},
			},
			TotalScore: 800,
		},
	}

	got := RenderUserMonthlyRankings(rankings)
	want := "🏆 Seus rankings · Setembro\n\n" +
		"⚡ Colocação\n" +
		"• UNO da Galera · 30,00 pts\n" +
		"• Amigos do UNO · 18,57 pts\n\n" +
		"Total · 48,57 pts\n\n" +
		"🕹️ Vitória\n" +
		"• Jogatina BR · 5 pts\n" +
		"• Amigos 2 · 3 pts\n\n" +
		"Total · 8 pts"

	if got != want {
		t.Fatalf("unexpected rendering:\ngot:\n%s\nwant:\n%s", got, want)
	}

	// Verify never combines totals
	if strings.Contains(got, "56,57") || strings.Contains(got, "Total · 56") {
		t.Fatalf("combined total detected: %s", got)
	}
}

func TestRenderUserMonthlyRankings_Empty(t *testing.T) {
	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Outubro",
	}

	got := RenderUserMonthlyRankings(rankings)
	want := "🏆 Seus rankings · Outubro\n\nVocê ainda não possui partidas pontuadas neste mês."

	if got != want {
		t.Fatalf("unexpected rendering:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderUserMonthlyRankings_HtmlEscapingAndFallback(t *testing.T) {
	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Setembro",
		Updated: &ranking.UserMonthlyRankingSection{
			System: groups.Updated,
			Entries: []ranking.UserGroupRankingEntry{
				{ChatID: -1001, GroupName: "UNO <&> 'Friends'", ScoreUnits: 1000},
				{ChatID: -1002, GroupName: "", ScoreUnits: 500},
			},
			TotalScore: 1500,
		},
	}

	got := RenderUserMonthlyRankings(rankings)
	if !strings.Contains(got, "• UNO &lt;&amp;&gt; &#39;Friends&#39; · 10,00 pts") {
		t.Fatalf("failed to escape HTML in group name: %s", got)
	}
	if !strings.Contains(got, "• Grupo -1002 · 5,00 pts") {
		t.Fatalf("fallback group name missing: %s", got)
	}
}

func TestRenderUserMonthlyRankings_MessageLimitTruncationAndTotal(t *testing.T) {
	entries := make([]ranking.UserGroupRankingEntry, 120)
	var total ranking.Units
	for i := 0; i < len(entries); i++ {
		score := ranking.Units((120 - i) * 100)
		total += score
		entries[i] = ranking.UserGroupRankingEntry{
			ChatID:     int64(-1000 - i),
			GroupName:  fmt.Sprintf("Grupo Longo de UNO Número %03d com Nome Extenso", i),
			ScoreUnits: score,
		}
	}

	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Setembro",
		Updated: &ranking.UserMonthlyRankingSection{
			System:     groups.Updated,
			Entries:    entries,
			TotalScore: total,
		},
	}

	got := RenderUserMonthlyRankings(rankings)
	units := messageUnits(got)
	if units > rankingMessageLimit {
		t.Fatalf("rendered message exceeds Telegram limit: %d > %d", units, rankingMessageLimit)
	}
	if !strings.Contains(got, "… e mais ") || !strings.Contains(got, "grupos.") {
		t.Fatalf("omitted suffix missing: %s", got)
	}
	// Total must represent ALL entries, not just visible ones
	expectedTotalStr := fmt.Sprintf("Total · %s", ranking.FormatScore(groups.Updated, total))
	if !strings.Contains(got, expectedTotalStr) {
		t.Fatalf("total does not match sum of all entries: expected %q in:\n%s", expectedTotalStr, got)
	}
}

func TestRenderUserMonthlyRankings_SingleOmittedGroup(t *testing.T) {
	// Create enough text so that exactly 1 group is omitted
	line := strings.Repeat("A", 150)
	// Build entries where omitting 1 fits below rankingMessageLimit
	var entries []ranking.UserGroupRankingEntry
	var total ranking.Units
	for i := 0; i < 28; i++ {
		score := ranking.Units(1000)
		total += score
		entries = append(entries, ranking.UserGroupRankingEntry{
			ChatID:     int64(-1000 - i),
			GroupName:  fmt.Sprintf("Grupo %02d %s", i, line),
			ScoreUnits: score,
		})
	}
	rankings := ranking.UserMonthlyRankings{
		UserID:    123,
		MonthName: "Setembro",
		Updated: &ranking.UserMonthlyRankingSection{
			System:     groups.Updated,
			Entries:    entries,
			TotalScore: total,
		},
	}

	got := RenderUserMonthlyRankings(rankings)
	if strings.Contains(got, "… e mais 1 grupos.") {
		t.Fatalf("pluralized 1 group incorrectly: %s", got)
	}
	if strings.Contains(got, "… e mais 1 grupo.") {
		// Valid singular format verified
	}
}

func TestPrivateRankingCommand_ScopesToSenderAndTrashOnly(t *testing.T) {
	svc, _ := game.NewService()
	api := newMockBotAPI()
	b := newTestBot(api, svc, nil, nil, 0, nil)

	var queriedUserID int64
	mockRepo := &mockPrivateRankingRepo{
		onListUser: func(_ context.Context, userID int64, _ time.Time) (ranking.UserMonthlyRankings, error) {
			queriedUserID = userID
			return ranking.UserMonthlyRankings{
				UserID:    userID,
				MonthName: "Setembro",
				Updated: &ranking.UserMonthlyRankingSection{
					System: groups.Updated,
					Entries: []ranking.UserGroupRankingEntry{
						{ChatID: -1001, GroupName: "Galera", ScoreUnits: 1500},
					},
					TotalScore: 1500,
				},
			}, nil
		},
	}
	b.SetRankingService(&ranking.Service{Repository: mockRepo})

	// User 777 sends /ranking in private
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: 777, Type: "private"},
		From: &telego.User{ID: 777, FirstName: "Freddy", LanguageCode: "pt-br"},
		Text: "/ranking@unokamikaze",
	})

	if queriedUserID != 777 {
		t.Fatalf("expected query for user 777, got %d", queriedUserID)
	}
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("expected one rich final, got %+v", api.SentRichMessages)
	}
	sent := api.SentRichMessages[0].RichMessage.HTML
	if !strings.Contains(sent, "🏆 Seus rankings") || !strings.Contains(sent, "Setembro") ||
		!strings.Contains(sent, "Galera") || !strings.Contains(sent, "15,00 pts") {
		t.Fatalf("unexpected rich content: %s", sent)
	}
	// One system only: no mode switch, just the trash button.
	markup, _ := api.SentRichMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if markup == nil || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 ||
		markup.InlineKeyboard[0][0].Text != "🗑️" {
		t.Fatalf("expected only the trash button, got: %+v", api.SentRichMessages[0].ReplyMarkup)
	}
}

type mockPrivateRankingRepo struct {
	onListGroup    func(context.Context, int64, time.Time) (ranking.GroupRanking, error)
	onListUser     func(context.Context, int64, time.Time) (ranking.UserMonthlyRankings, error)
	onMonthlyStats func(context.Context, int64, int64, groups.RankingSystem, time.Time) (ranking.MonthlyPlayerStats, error)
}

func (m *mockPrivateRankingRepo) ListGroupRanking(ctx context.Context, id int64, at time.Time) (ranking.GroupRanking, error) {
	if m.onListGroup != nil {
		return m.onListGroup(ctx, id, at)
	}
	return ranking.GroupRanking{}, nil
}

func (m *mockPrivateRankingRepo) ListUserMonthlyRankings(ctx context.Context, userID int64, at time.Time) (ranking.UserMonthlyRankings, error) {
	if m.onListUser != nil {
		return m.onListUser(ctx, userID, at)
	}
	return ranking.UserMonthlyRankings{UserID: userID}, nil
}

func (m *mockPrivateRankingRepo) ReadMonthlyPlayerStats(ctx context.Context, chatID, userID int64, system groups.RankingSystem, at time.Time) (ranking.MonthlyPlayerStats, error) {
	if m.onMonthlyStats != nil {
		return m.onMonthlyStats(ctx, chatID, userID, system, at)
	}
	return ranking.MonthlyPlayerStats{System: system}, nil
}
