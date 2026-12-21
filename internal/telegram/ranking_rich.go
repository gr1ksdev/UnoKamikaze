package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/mymmrac/telego"
)

// Private ranking is streamed as a rich draft (title, then one section at a
// time) and persisted with a final sendRichMessage. The draft is cosmetic:
// any draft failure is logged and the final message still goes out, and if
// the rich final is refused the plain-text rendering is sent instead, so the
// user always gets their ranking.
const (
	rankingDraftInterval = 350 * time.Millisecond
	rankingRichSendLimit = 10 * time.Second
	// Rich messages have their own size budget; keep the table comfortably
	// below the plain-text limit and fold the tail into a "… e mais N" row.
	rankingRichLimit = 3500
)

// rankingDraftSeq seeds draft ids; the Bot API requires a non-zero id and
// animates changes that reuse the same id, so each /ranking gets a fresh one.
var rankingDraftSeq atomic.Int64

func init() { rankingDraftSeq.Store(time.Now().Unix()) }

// rankingDraftSleep is swapped in tests so the flow does not really wait.
var rankingDraftSleep = func(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func rankingRichTitle(rankings ranking.UserMonthlyRankings) string {
	var text strings.Builder
	text.WriteString("<h2>🏆 Seus rankings</h2>")
	if rankings.MonthName != "" {
		fmt.Fprintf(&text, "<p>%s</p>", html.EscapeString(rankings.MonthName))
	}
	return text.String()
}

func rankingRichSection(sec *ranking.UserMonthlyRankingSection, header string, budget int) string {
	var text strings.Builder
	fmt.Fprintf(&text, "<h3>%s</h3>", header)
	text.WriteString(`<table bordered striped><tr><th>Grupo</th><th>Pontos</th></tr>`)
	shown := 0
	for _, entry := range sec.Entries {
		row := fmt.Sprintf("<tr><td>%s</td><td align=\"right\">%s</td></tr>",
			rankingGroupName(entry.GroupName, entry.ChatID),
			ranking.FormatScore(sec.System, entry.ScoreUnits))
		if shown > 0 && text.Len()+len(row) > budget {
			break
		}
		text.WriteString(row)
		shown++
	}
	if omitted := len(sec.Entries) - shown; omitted > 0 {
		label := fmt.Sprintf("… e mais %d grupos", omitted)
		if omitted == 1 {
			label = "… e mais 1 grupo"
		}
		fmt.Fprintf(&text, "<tr><td>%s</td><td></td></tr>", label)
	}
	fmt.Fprintf(&text, "<tr><td><b>Total</b></td><td align=\"right\"><b>%s</b></td></tr></table>",
		ranking.FormatScore(sec.System, sec.TotalScore))
	return text.String()
}

// rankingRichStages returns the progressive draft bodies and the final body:
// title alone, title plus the first section, then everything.
func rankingRichStages(rankings ranking.UserMonthlyRankings) []string {
	title := rankingRichTitle(rankings)
	hasUpdated := rankings.Updated != nil && len(rankings.Updated.Entries) > 0
	hasLegacy := rankings.Legacy != nil && len(rankings.Legacy.Entries) > 0
	if !hasUpdated && !hasLegacy {
		return []string{
			title,
			title + "<hr/><p>Você ainda não possui partidas pontuadas neste mês.</p>",
		}
	}
	stages := []string{title}
	current := title + "<hr/>"
	if hasUpdated {
		current += rankingRichSection(rankings.Updated, "⚡ Colocação", rankingRichLimit)
		stages = append(stages, current)
	}
	if hasLegacy {
		current += rankingRichSection(rankings.Legacy, "🕹️ Vitória", rankingRichLimit)
		stages = append(stages, current)
	}
	return stages
}

// sendPrivateRankingRich streams the draft stages and sends the final rich
// message, falling back to the plain-text rendering when the final is refused.
func (h *CommandHandler) sendPrivateRankingRich(ctx context.Context, chatID int64, rankings ranking.UserMonthlyRankings) {
	stages := rankingRichStages(rankings)
	final := stages[len(stages)-1]
	drafts := stages[:len(stages)-1]
	draftID := int(rankingDraftSeq.Add(1))

	for _, stage := range drafts {
		draftCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
		err := h.bot.SendRichMessageDraft(draftCtx, &telego.SendRichMessageDraftParams{
			ChatID:      chatID,
			DraftID:     draftID,
			RichMessage: telego.InputRichMessage{HTML: stage},
		})
		cancel()
		if err != nil {
			h.logger.DebugContext(ctx, "ranking rich draft failed, sending final directly",
				"chat_id", chatID, "error", err.Error())
			break
		}
		rankingDraftSleep(ctx, rankingDraftInterval)
	}

	sendCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
	_, err := h.bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
		ChatID:          telego.ChatID{ID: chatID},
		RichMessage:     telego.InputRichMessage{HTML: final},
		ReplyParameters: replyParameters(ctx),
	})
	cancel()
	if err == nil {
		return
	}
	h.logger.WarnContext(ctx, "ranking rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	fallbackCtx, cancelFallback := context.WithTimeout(ctx, rankingRichSendLimit)
	defer cancelFallback()
	h.reply(fallbackCtx, chatID, RenderUserMonthlyRankings(rankings), nil)
}
