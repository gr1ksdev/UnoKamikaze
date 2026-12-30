package telegram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/mymmrac/telego"
)

// SetResultRepository wires synchronous closure only. No goroutine, queue,
// outbox, engine snapshot or database access is added to nonterminal actions.
func (b *Bot) SetResultRepository(repository ranking.Repository) {
	b.resultRepository = repository
	b.finalizer = &game.Finalizer{Service: b.service, Repository: repository}
	b.cmdHandler.finalize = b.finalizeOutcome
	b.inlineHandler.finalize = b.finalizeOutcome
}

// finalizeOutcome waits for COMMIT, then returns an optional notification
// replacing the handler's unscored final summary. No notification is
// returned for failed persistence, N<2 or a previously committed retry.
func (b *Bot) finalizeOutcome(ctx context.Context, outcome game.Outcome) func() {
	if outcome.Completed == nil || b.resultRepository == nil {
		return nil
	}
	if b.finalizer != nil && b.finalizer.Notify != nil {
		commit, err := b.finalizer.Commit(ctx, *outcome.Completed)
		if err == nil && commit.Scored && !commit.AlreadyPersisted {
			return func() {}
		}
		return nil
	}
	result, err := b.persistResult(ctx, *outcome.Completed)
	if err != nil || result == nil {
		return nil
	}
	return func() { b.notifyPoints(ctx, *result) }
}

// persistResult acknowledges only confirmed commits. An indeterminate commit
// keeps the immutable memory result for an idempotent retry using the same ID.
func (b *Bot) persistResult(ctx context.Context, input ranking.Result) (*ranking.Result, error) {
	if b.finalizer == nil {
		b.finalizer = &game.Finalizer{Service: b.service, Repository: b.resultRepository}
	}
	commit, err := b.finalizer.Commit(ctx, input)
	if err != nil {
		b.logger.Error("result pending; persistence failed", "game_id", input.GameID)
		return nil, err
	}
	if !commit.Scored || commit.AlreadyPersisted || b.finalizer.Notify != nil {
		return nil, nil
	}
	result, err := ranking.Prepare(input)
	return &result, err
}

func (b *Bot) SetFinalizer(f *game.Finalizer) { b.finalizer = f }
func (b *Bot) NotifyCommitted(ctx context.Context, result ranking.Result) {
	b.notifyPoints(ctx, result)
}

// notifyPoints is a system message: points, the ranking after them
// and the end-of-duel card follow the winner's language.
func (b *Bot) notifyPoints(ctx context.Context, result ranking.Result) {
	lang := langFrom(ctx)
	for _, p := range result.Players {
		if p.Position == 1 {
			lang = b.languageForID(ctx, p.UserID)
			break
		}
	}
	ctx = withLanguage(ctx, lang)
	if result.RoomType == ranking.RoomDuel {
		if b.x1Repo == nil || len(result.Players) < 2 {
			return
		}
		pair, err := b.x1Repo.GetPair(ctx, result.Players[0].UserID, result.Players[1].UserID)
		if err != nil {
			b.logger.Warn("failed to read duel standings", "game_id", result.GameID, "error", err)
			return
		}
		if err := sendX1Rich(ctx, b.api, result.ChatID, renderX1EndRich(lang, pair), renderX1End(lang, pair), nil); err != nil {
			b.logger.Warn("failed to send duel result", "game_id", result.GameID, "error", err)
		}
		return
	}
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err := b.api.SendMessage(sendCtx, &telego.SendMessageParams{ChatID: telego.ChatID{ID: result.ChatID}, Text: renderPoints(lang, result), ParseMode: "HTML"})
	cancel()
	if err != nil {
		b.logger.Warn("failed to send committed game points", "game_id", result.GameID, "chat_id", result.ChatID, "error", err)
	}
	// Telegram delivery does not roll back scores or retain/requeue a DB result.
	// Post-match ranking is the table alone, no statistics card: the card
	// only comes when a user asks with /ranking (Gabriel, 2026-12-29).
	// The winner still owns the trash button.
	var winner *rankingSubject
	for _, p := range result.Players {
		if p.Position == 1 {
			winner = &rankingSubject{userID: p.UserID, name: p.DisplayName}
			break
		}
	}
	b.cmdHandler.handleRanking(ctx, result.ChatID, lang, winner, "", false)
}

func renderPoints(lang i18n.Lang, result ranking.Result) string {
	r := result.Clone()
	// Placed users in placement order, then unplaced audit participants by ID.
	// Sorting is presentation only; it never creates an abandonment placement.
	slices.SortFunc(r.Players, func(a, b ranking.Player) int {
		if a.Eligible() != b.Eligible() {
			if a.Eligible() {
				return -1
			}
			return 1
		}
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		if a.UserID < b.UserID {
			return -1
		}
		if a.UserID > b.UserID {
			return 1
		}
		return 0
	})
	var text strings.Builder
	text.WriteString(i18n.T(lang, i18n.PointsTitle) + "\n")
	if r.FinishReason == "departure" {
		text.WriteString(i18n.T(lang, i18n.PointsDeparture) + "\n")
	}
	text.WriteByte('\n')
	for i, p := range r.Players {
		if i > 0 {
			text.WriteByte('\n')
		}
		if !p.Eligible() {
			text.WriteString(i18n.T(lang, i18n.PointsOutOfRanking, rankingName(p.DisplayName, p.UserID)))
		} else {
			fmt.Fprintf(&text, "%s %s · +%s", placementLabel(p.Position), rankingName(p.DisplayName, p.UserID), formatScoreLang(lang, r.RankingSystem, p.Score))
		}
	}
	return text.String()
}

// RetryPendingResults is an explicit synchronous application operation. When a
// retry newly commits, its points follow the final game message already sent by
// the original closure. Previously confirmed commits are never announced again.
func (b *Bot) RetryPendingResults(ctx context.Context) error {
	if b.resultRepository == nil {
		return errors.New("telegram: result repository is not configured")
	}
	for _, r := range b.service.PendingResults() {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := b.persistResult(ctx, r)
		if err != nil {
			return err
		}
		if result != nil {
			b.notifyPoints(ctx, *result)
		}
	}
	return nil
}
