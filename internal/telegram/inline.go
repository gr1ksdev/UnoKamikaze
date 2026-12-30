package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

type InlineHandler struct {
	finalize   func(context.Context, game.Outcome) func()
	languages  LanguageStore
	langCache  *sync.Map
	seenLangs  *seenLanguages
	bot        BotAPI
	service    *game.Service
	renderer   *Renderer
	tokens     *TokenStore
	current    *currentGameTracker
	tokenTTL   time.Duration
	dispatcher *Dispatcher
	logger     *slog.Logger
}

func NewInlineHandler(
	bot BotAPI,
	service *game.Service,
	renderer *Renderer,
	tokens *TokenStore,
	tokenTTL time.Duration,
	dispatcher *Dispatcher,
	logger *slog.Logger,
) *InlineHandler {
	if logger == nil {
		logger = slog.Default()
	}
	if tokenTTL <= 0 {
		tokenTTL = 2 * time.Minute
	}
	return &InlineHandler{
		langCache:  &sync.Map{},
		seenLangs:  newSeenLanguages(),
		bot:        bot,
		service:    service,
		renderer:   renderer,
		tokens:     tokens,
		current:    newCurrentGameTracker(),
		tokenTTL:   tokenTTL,
		dispatcher: dispatcher,
		logger:     logger,
	}
}

func (h *InlineHandler) HandleInlineQuery(ctx context.Context, query *telego.InlineQuery) {
	if query == nil {
		return
	}
	started := time.Now()

	actorID := uno.PlayerID(query.From.ID)
	// The hand is individual: it always follows its own player.
	lang := h.languageFor(ctx, &query.From)
	ctx = withLanguage(ctx, lang)
	h.renderer.userCache.Put(actorID, query.From.FirstName, query.From.Username)

	var results []telego.InlineQueryResult
	var nextOffset string

	// The chat input never carries an internal identifier: the bot resolves
	// the game from the player's current game.
	targetGameID, found := h.current.resolve(ctx, h.service, actorID)
	// Diagnostic trail for inline queries that never render on the client:
	// received -> answered/failed, always with the query id to correlate.
	h.logger.InfoContext(ctx, "inline query received",
		"query_id", query.ID, "user_id", actorID, "offset", query.Offset,
		"game_found", found, "game_id", targetGameID)
	if !found {
		results = append(results, &telego.InlineQueryResultArticle{
			Type:        "article",
			ID:          "no_game",
			Title:       i18n.T(lang, i18n.InlineNoGameTitle),
			Description: i18n.T(lang, i18n.InlineNoGameDesc),
			InputMessageContent: &telego.InputTextMessageContent{
				MessageText: i18n.T(lang, i18n.InlineNoGameText),
			},
		})
	} else {
		results, nextOffset = h.buildPlayerHandResults(ctx, lang, actorID, targetGameID, query.Offset)
	}

	// A cached sticker with an empty file id is always rejected by Telegram,
	// and one bad result rejects the whole batch. Drop such results up front.
	results, dropped := dropInvalidStickers(results)
	if dropped > 0 {
		h.logger.WarnContext(ctx, "dropped inline results with an empty sticker file id", "query_id", query.ID, "user_id", actorID, "dropped", dropped)
	}

	params := &telego.AnswerInlineQueryParams{
		InlineQueryID: query.ID,
		Results:       results,
		CacheTime:     0,
		IsPersonal:    true,
		NextOffset:    nextOffset,
	}

	if err := h.bot.AnswerInlineQuery(ctx, params); err != nil {
		stickerIDs := stickerFileIDs(results)
		h.logger.WarnContext(ctx, "failed to answer inline query", "query_id", query.ID, "user_id", actorID,
			"duration_ms", time.Since(started).Milliseconds(), "results", len(results),
			"error_type", fmt.Sprintf("%T", err), "error", err.Error(), "sticker_file_ids", stickerIDs)
		// Retry once with text articles on any error, not just
		// DOCUMENT_INVALID: a single invalid sticker file id makes Telegram
		// discard every result, and other rejections (flood, transient API
		// errors) likewise leave the player with no visible hand. The retry
		// preserves result IDs, so action tokens still work. If the query
		// already expired or transport is down the retry fails too; that is
		// logged and we stop — never loop on a query with a deadline.
		fallback := stickerResultsToArticles(lang, results)
		if len(fallback) == 0 {
			h.logger.WarnContext(ctx, "inline article fallback empty, query left unanswered", "query_id", query.ID, "user_id", actorID, "duration_ms", time.Since(started).Milliseconds())
			return
		}
		params.Results = fallback
		if err := h.bot.AnswerInlineQuery(ctx, params); err != nil {
			h.logger.WarnContext(ctx, "failed to answer inline query with article fallback", "query_id", query.ID, "user_id", actorID,
				"duration_ms", time.Since(started).Milliseconds(), "results", len(fallback),
				"error_type", fmt.Sprintf("%T", err), "error", err.Error())
		} else {
			h.logger.InfoContext(ctx, "inline query answered",
				"query_id", query.ID, "user_id", actorID, "results", len(fallback),
				"fallback", true, "duration_ms", time.Since(started).Milliseconds())
		}
	} else {
		h.logger.InfoContext(ctx, "inline query answered",
			"query_id", query.ID, "user_id", actorID, "results", len(results),
			"fallback", false, "duration_ms", time.Since(started).Milliseconds())
	}
}

// dropInvalidStickers removes cached sticker results without a file id, which
// would otherwise make Telegram reject the entire inline answer.
func dropInvalidStickers(results []telego.InlineQueryResult) ([]telego.InlineQueryResult, int) {
	kept := results[:0]
	dropped := 0
	for _, result := range results {
		if sticker, ok := result.(*telego.InlineQueryResultCachedSticker); ok && sticker.StickerFileID == "" {
			dropped++
			continue
		}
		kept = append(kept, result)
	}
	return kept, dropped
}

// stickerFileIDs lists the file ids in a batch for diagnosing bad stickers.
func stickerFileIDs(results []telego.InlineQueryResult) []string {
	ids := make([]string, 0)
	for _, result := range results {
		if sticker, ok := result.(*telego.InlineQueryResultCachedSticker); ok {
			ids = append(ids, sticker.StickerFileID)
		}
	}
	return ids
}

// stickerResultsToArticles converts sticker results into text articles. The
// result ID is preserved so ChosenInlineResult still consumes the same action
// token, and the card sticker is no longer needed to identify the play.
func stickerResultsToArticles(lang i18n.Lang, results []telego.InlineQueryResult) []telego.InlineQueryResult {
	fallback := make([]telego.InlineQueryResult, 0, len(results))
	for _, result := range results {
		sticker, ok := result.(*telego.InlineQueryResultCachedSticker)
		if !ok {
			fallback = append(fallback, result)
			continue
		}
		var title, description string
		if content, ok := sticker.InputMessageContent.(*telego.InputTextMessageContent); ok {
			title = strings.SplitN(content.MessageText, "\n", 2)[0]
		}
		if title == "" {
			title = cardLabelFromResultID(lang, sticker.ID)
		}
		if description == "" {
			description = i18n.T(lang, i18n.InlineTapToPlay)
		}
		content := sticker.InputMessageContent
		if content == nil {
			content = &telego.InputTextMessageContent{MessageText: title}
		}
		fallback = append(fallback, &telego.InlineQueryResultArticle{
			Type:                "article",
			ID:                  sticker.ID,
			Title:               title,
			Description:         description,
			InputMessageContent: content,
		})
	}
	return fallback
}

// cardLabelFromResultID derives a readable label from a sticker's result ID:
// playable cards use the action token prefix, grey cards carry "grey_<card>_<i>".
func cardLabelFromResultID(lang i18n.Lang, id string) string {
	if strings.HasPrefix(id, "grey_") {
		return i18n.T(lang, i18n.InlineCardUnavailable)
	}
	if strings.HasPrefix(id, "info_") {
		return i18n.T(lang, i18n.InlineGameState)
	}
	return i18n.T(lang, i18n.InlinePlayCard)
}

func (h *InlineHandler) buildPlayerHandResults(
	ctx context.Context,
	lang i18n.Lang,
	actorID uno.PlayerID,
	gameID uno.GameID,
	offsetStr string,
) ([]telego.InlineQueryResult, string) {
	view, err := h.service.PlayerView(ctx, game.Actor{PlayerID: actorID}, gameID)
	if errors.Is(err, game.ErrGameClosed) {
		return []telego.InlineQueryResult{&telego.InlineQueryResultArticle{
			Type:                "article",
			ID:                  "closed_game",
			Title:               i18n.T(lang, i18n.InlineClosedTitle),
			Description:         i18n.T(lang, i18n.InlineClosedDesc),
			InputMessageContent: &telego.InputTextMessageContent{MessageText: i18n.T(lang, i18n.InlineClosedDesc)},
		}}, ""
	}
	if err != nil {
		return []telego.InlineQueryResult{
			&telego.InlineQueryResultArticle{
				Type:        "article",
				ID:          "unavailable_game",
				Title:       i18n.T(lang, i18n.InlineUnavailableTitle),
				Description: i18n.T(lang, i18n.InlineUnavailableDesc),
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: i18n.T(lang, i18n.InlineUnavailableText),
				},
			},
		}, ""
	}

	if view.Public.Phase == uno.Lobby {
		return []telego.InlineQueryResult{
			&telego.InlineQueryResultArticle{
				Type:        "article",
				ID:          fmt.Sprintf("lobby_%s", gameID),
				Title:       i18n.T(lang, i18n.InlineLobbyTitle),
				Description: i18n.T(lang, i18n.InlineLobbyDesc),
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: i18n.T(lang, i18n.InlineLobbyText, view.Public.ChatName),
					ParseMode:   "HTML",
				},
				ReplyMarkup: makeGameButtons(lang, view.Public),
			},
		}, ""
	}

	var results []telego.InlineQueryResult
	sortedHand := sortHand(view.Hand)

	// 1. Action controls if it's the player's turn
	if view.Public.Phase == uno.ChoosingPlayer {
		return h.playerChoiceResults(lang, actorID, view), ""
	}
	if view.Public.Phase == uno.BlockingSwap {
		return h.swapBlockResults(lang, actorID, view, offsetStr)
	}
	if view.Public.Phase == uno.ChoosingColor {
		if view.Public.ColorChooserID == actorID {
			// 4 color articles come first; the chooser's hand goes last so the
			// colour options stay at the top of the inline list.
			colors := []struct {
				color uno.Color
				name  string
			}{
				{uno.Red, ColorIcon(uno.Red) + " " + ColorName(lang, uno.Red)},
				{uno.Blue, ColorIcon(uno.Blue) + " " + ColorName(lang, uno.Blue)},
				{uno.Green, ColorIcon(uno.Green) + " " + ColorName(lang, uno.Green)},
				{uno.Yellow, ColorIcon(uno.Yellow) + " " + ColorName(lang, uno.Yellow)},
			}
			for _, c := range colors {
				tok, _ := h.tokens.CreateActionToken(actorID, gameID, view.Public.ChatID, uno.Action{
					Type:     uno.ChooseColor,
					PlayerID: actorID,
					Color:    c.color,
					Revision: view.Public.Revision,
				}, h.tokenTTL)

				results = append(results, &telego.InlineQueryResultArticle{
					Type:        "article",
					ID:          tok,
					Title:       i18n.T(lang, i18n.InlineChooseColorTitle),
					Description: c.name,
					InputMessageContent: &telego.InputTextMessageContent{
						MessageText: c.name,
					},
				})
			}

			// The chooser always sees their own hand, but last, after the four
			// colour options. A pending swap still hides the target's cards.
			if len(sortedHand) > 0 {
				var descs []string
				for _, cv := range sortedHand {
					descs = append(descs, CardRepr(lang, cv.Card))
				}
				results = append(results, &telego.InlineQueryResultArticle{
					Type:        "article",
					ID:          fmt.Sprintf("hand_%s_%d", gameID, view.Public.Revision),
					Title:       i18n.T(lang, i18n.InlineCardsTitle),
					Description: strings.Join(descs, ", "),
					InputMessageContent: &telego.InputTextMessageContent{
						MessageText: h.renderer.RenderPublicState(lang, view.Public),
						ParseMode:   "HTML",
					},
				})
			}

			return results, ""
		}

		// Other player viewing hand during ChoosingColor
		chooserName := h.renderer.userCache.GetRawNameLang(lang, view.Public.ColorChooserID)
		results = append(results, &telego.InlineQueryResultArticle{
			Type:        "article",
			ID:          fmt.Sprintf("wait_%s_%d", gameID, view.Public.Revision),
			Title:       i18n.T(lang, i18n.InlineWaitingColorTitle),
			Description: i18n.T(lang, i18n.InlineWaitingColorDesc, chooserName),
			InputMessageContent: &telego.InputTextMessageContent{
				MessageText: h.renderer.RenderPublicState(lang, view.Public),
				ParseMode:   "HTML",
			},
		})

		if len(sortedHand) > 0 {
			var descs []string
			for _, cv := range sortedHand {
				descs = append(descs, CardRepr(lang, cv.Card))
			}
			results = append(results, &telego.InlineQueryResultArticle{
				Type:        "article",
				ID:          fmt.Sprintf("hand_%s_%d", gameID, view.Public.Revision),
				Title:       i18n.T(lang, i18n.InlineYourCardsTitle),
				Description: strings.Join(descs, ", "),
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: h.renderer.RenderPublicState(lang, view.Public),
					ParseMode:   "HTML",
				},
			})
		}

		return results, ""
	} else if view.Public.Phase == uno.TakingTurn && view.Public.CurrentTurn == actorID {
		if view.DrawnCardID == "" {
			// Player can draw
			tokDraw, _ := h.tokens.CreateActionToken(actorID, gameID, view.Public.ChatID, uno.Action{
				Type:     uno.DrawCard,
				PlayerID: actorID,
				Revision: view.Public.Revision,
			}, h.tokenTTL)

			n := view.Public.DrawCounter
			if n == 0 {
				n = 1
			}
			msgText := i18n.T(lang, i18n.InlineDrawing, n, i18n.CardWord(lang, n))

			results = append(results, &telego.InlineQueryResultCachedSticker{
				Type:          "sticker",
				ID:            tokDraw,
				StickerFileID: Stickers["option_draw"],
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: msgText,
				},
			})

			if view.Public.CanCallBluff {
				tokBluff, _ := h.tokens.CreateActionToken(actorID, gameID, view.Public.ChatID, uno.Action{
					Type:     uno.CallBluff,
					PlayerID: actorID,
					Revision: view.Public.Revision,
				}, h.tokenTTL)

				results = append(results, &telego.InlineQueryResultCachedSticker{
					Type:          "sticker",
					ID:            tokBluff,
					StickerFileID: Stickers["option_bluff"],
					InputMessageContent: &telego.InputTextMessageContent{
						MessageText: i18n.T(lang, i18n.InlineChallengeBluff),
					},
				})
			}
		} else {
			// Player drew already, can pass
			tokPass, _ := h.tokens.CreateActionToken(actorID, gameID, view.Public.ChatID, uno.Action{
				Type:     uno.PassTurn,
				PlayerID: actorID,
				Revision: view.Public.Revision,
			}, h.tokenTTL)

			results = append(results, &telego.InlineQueryResultCachedSticker{
				Type:          "sticker",
				ID:            tokPass,
				StickerFileID: Stickers["option_pass"],
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: i18n.T(lang, i18n.InlinePass),
				},
			})
		}
	}

	// 3. Hand cards with pagination
	offset := 0
	if offsetStr != "" {
		if cursor, err := h.tokens.GetCursor(offsetStr, actorID); err == nil &&
			cursor.Kind == CursorKindHand &&
			cursor.GameID == gameID &&
			cursor.Revision == view.Public.Revision {
			offset = cursor.Offset
		}
	}

	if offset < len(sortedHand) {
		end := offset + 40 // Leave room for header + controls (total < 50)
		if end > len(sortedHand) {
			end = len(sortedHand)
		}

		for i := offset; i < end; i++ {
			cv := sortedHand[i]
			if cv.Playable {
				tokPlay, _ := h.tokens.CreateActionToken(actorID, gameID, view.Public.ChatID, uno.Action{
					Type:     uno.PlayCard,
					PlayerID: actorID,
					CardID:   cv.Card.ID,
					Revision: view.Public.Revision,
				}, h.tokenTTL)

				stickerID := GetCardStickerID(cv.Card)
				results = append(results, &telego.InlineQueryResultCachedSticker{
					Type:          "sticker",
					ID:            tokPlay,
					StickerFileID: stickerID,
				})
			} else {
				greyStickerID := GetCardStickerGreyID(cv.Card)
				results = append(results, &telego.InlineQueryResultCachedSticker{
					Type:          "sticker",
					ID:            fmt.Sprintf("grey_%s_%d", cv.Card.ID, i),
					StickerFileID: greyStickerID,
					InputMessageContent: &telego.InputTextMessageContent{
						// A grey card is still a tap that posts a message to the
						// group. Publish the same authoritative state as /state,
						// never an error lecture about the card.
						MessageText: h.renderer.RenderPublicState(lang, view.Public),
						ParseMode:   "HTML",
					},
				})
			}
		}

		if view.Public.Phase == uno.TakingTurn && view.Public.CurrentTurn == actorID {
			results = append(results, &telego.InlineQueryResultCachedSticker{
				Type:          "sticker",
				ID:            fmt.Sprintf("info_%s_%d", gameID, view.Public.Revision),
				StickerFileID: Stickers["option_info"],
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: h.renderer.RenderPublicState(lang, view.Public),
					ParseMode:   "HTML",
				},
			})
		}

		nextOffset := ""
		if end < len(sortedHand) {
			if curTok, err := h.tokens.CreateCursorToken(actorID, CursorKindHand, gameID, view.Public.Revision, end, h.tokenTTL); err == nil {
				nextOffset = curTok
			}
		}

		return results, nextOffset
	}

	return results, ""
}

func (h *InlineHandler) HandleChosenInlineResult(ctx context.Context, chosen *telego.ChosenInlineResult) bool {
	if chosen == nil {
		return true
	}

	actorID := uno.PlayerID(chosen.From.ID)
	// The narrator follows whoever just acted.
	lang := h.languageFor(ctx, &chosen.From)
	h.renderer.userCache.Put(actorID, chosen.From.FirstName, chosen.From.Username)

	tokenStr := chosen.ResultID
	if strings.HasPrefix(tokenStr, "grey_") || strings.HasPrefix(tokenStr, "select_") || strings.HasPrefix(tokenStr, "no_") || strings.HasPrefix(tokenStr, "info_") || strings.HasPrefix(tokenStr, "hand_") || strings.HasPrefix(tokenStr, "wait_") {
		return true
	}

	actionToken, status := h.tokens.ConsumeAction(tokenStr, actorID)
	if status != ConsumeOK {
		h.logger.DebugContext(ctx, "ignoring unconsumed action token in chosen inline result", "status", status, "user_id", actorID)
		return true
	}
	// Playing a card makes this the player's current game.
	h.current.Set(actorID, actionToken.GameID)

	// Schedule the state change in the designated chat worker queue to ensure in-order execution
	accepted := h.dispatcher.EnqueueChat(actionToken.ChatID, func(taskCtx context.Context) {
		taskCtx = withLanguage(taskCtx, lang)
		actor := game.Actor{PlayerID: actorID, ChatID: actionToken.ChatID}
		_ = h.service.ObservePlayer(taskCtx, actor, actionToken.GameID, observedName(chosen.From), chosen.From.Username)
		outcome, err := h.service.Apply(taskCtx, actor, actionToken.GameID, actionToken.Action)
		if err != nil {
			h.replyActionError(taskCtx, actorID, tokenStr, actionToken, err)
			return
		}

		var notify func()
		if h.finalize != nil {
			notify = h.finalize(taskCtx, outcome)
		}
		// Success!
		h.tokens.SetActionResult(tokenStr, "confirmed")
		if outcome.View.Closed {
			h.tokens.InvalidateGame(actionToken.GameID)
		}
		if notify != nil {
			notify()
			return
		}

		var unoStarted time.Time
		var unoPlayerID uno.PlayerID
		for _, ev := range outcome.Events {
			if ev.Type == uno.UnoAnnounced {
				unoStarted = time.Now()
				unoPlayerID = ev.PlayerID
				if _, err := h.bot.SendMessage(taskCtx, &telego.SendMessageParams{
					ChatID:    telego.ChatID{ID: int64(actionToken.ChatID)},
					Text:      i18n.T(lang, i18n.UnoAnnouncement, h.renderer.PlayerLink(lang, ev.PlayerID, outcome.View)),
					ParseMode: "HTML",
				}); err != nil {
					h.logger.WarnContext(taskCtx, "failed to send UNO announcement",
						"chat_id", actionToken.ChatID, "player_id", ev.PlayerID,
						"duration_ms", time.Since(unoStarted).Milliseconds(), "error", err.Error())
				} else {
					h.logger.InfoContext(taskCtx, "UNO announcement sent",
						"chat_id", actionToken.ChatID, "player_id", ev.PlayerID,
						"duration_ms", time.Since(unoStarted).Milliseconds())
				}
			}
		}

		confText := h.renderer.RenderActionConfirmation(lang, actorID, actionToken.Action, outcome)
		if strings.TrimSpace(confText) == "" {
			// Entering the block window intentionally posts nothing: any public
			// line would reveal that the target holds the Skip card.
			return
		}
		params := &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: int64(actionToken.ChatID)},
			Text:      confText,
			ParseMode: "HTML",
		}
		if markup := makeGameButtons(lang, outcome.View); markup != nil {
			params.ReplyMarkup = markup
		}
		_, _ = h.bot.SendMessage(taskCtx, params)
		if !unoStarted.IsZero() {
			h.logger.InfoContext(taskCtx, "UNO announcement flow completed",
				"chat_id", actionToken.ChatID, "player_id", unoPlayerID,
				"duration_ms", time.Since(unoStarted).Milliseconds())
		}
	})
	if !accepted {
		h.tokens.ReleaseAction(tokenStr, actorID)
		h.logger.WarnContext(ctx, "failed to enqueue chosen inline action, token released for retry", "chat_id", actionToken.ChatID, "user_id", actorID)
		return false
	}
	return true
}

// Failed actions use current public context, never the old token's turn.
func (h *InlineHandler) replyActionError(ctx context.Context, actorID uno.PlayerID, tokenStr string, token ActionToken, actionErr error) {
	status := "rejected"
	if errors.Is(actionErr, uno.ErrStaleRevision) {
		status = "stale"
	}
	h.tokens.SetActionResult(tokenStr, status)

	lang := langFrom(ctx)
	view, viewErr := h.service.PublicView(ctx, token.GameID)
	var text string
	var markup *telego.InlineKeyboardMarkup
	switch {
	case viewErr != nil:
		text = i18n.T(lang, i18n.ErrGameUnavailable)
	case view.Closed || view.Phase == uno.Finished:
		text = i18n.T(lang, i18n.ErrGameClosedMsg)
	default:
		// Always the full authoritative state, exactly like /state: top card,
		// the pending decision and the order with each player's card count.
		state := h.renderer.RenderPublicState(lang, view)
		if status == "stale" {
			// Only the hint why the old menu must be reopened; no card identity
			// and no invented state.
			text = i18n.T(lang, i18n.StaleSelection) + "\n\n" + state
		} else {
			text = state
		}
		// A player who left or already placed cannot reopen a private hand.
		if _, err := h.service.PlayerView(ctx, game.Actor{PlayerID: actorID, ChatID: token.ChatID}, token.GameID); err == nil {
			markup = makeGameButtons(lang, view)
		}
	}

	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: int64(token.ChatID)},
		Text:      text,
		ParseMode: "HTML",
	}
	if markup != nil {
		params.ReplyMarkup = markup
	}
	_, _ = h.bot.SendMessage(ctx, params)
}

func sortHand(hand []game.CardView) []game.CardView {
	sorted := make([]game.CardView, len(hand))
	copy(sorted, hand)
	slices.SortStableFunc(sorted, func(a, b game.CardView) int {
		ar := colorSortRank(a.Card.Color, a.Card.Rank)
		br := colorSortRank(b.Card.Color, b.Card.Rank)
		if ar != br {
			return ar - br
		}
		if a.Card.Rank != b.Card.Rank {
			return int(a.Card.Rank) - int(b.Card.Rank)
		}
		return strings.Compare(string(a.Card.ID), string(b.Card.ID))
	})
	return sorted
}

func colorSortRank(c uno.Color, r uno.Rank) int {
	if r >= uno.Wild {
		return 99
	}
	switch c {
	case uno.Red:
		return 0
	case uno.Blue:
		return 1
	case uno.Green:
		return 2
	case uno.Yellow:
		return 3
	default:
		return 98
	}
}

// playerChoiceResults shares the wildcard's inline selection flow. Only names
// and public counts identify targets; no opponent's hand is exposed.
func (h *InlineHandler) playerChoiceResults(lang i18n.Lang, actorID uno.PlayerID, view game.PlayerGameView) []telego.InlineQueryResult {
	var results []telego.InlineQueryResult
	if view.Public.PlayerChooserID == actorID {
		// Keeping the hand comes first: it is the safe default and should not
		// be buried after a long list of possible swap targets.
		token, err := h.tokens.CreateActionToken(actorID, view.Public.GameID, view.Public.ChatID, uno.Action{
			Type: uno.KeepHand, PlayerID: actorID, Revision: view.Public.Revision,
		}, h.tokenTTL)
		if err == nil {
			results = append(results, &telego.InlineQueryResultArticle{
				Type: "article", ID: token, Title: i18n.T(lang, i18n.InlineKeepHandTitle),
				Description:         i18n.T(lang, i18n.InlineKeepHandDesc),
				InputMessageContent: &telego.InputTextMessageContent{MessageText: i18n.T(lang, i18n.InlineKeepHandText)},
			})
		}
		for _, player := range view.Public.Players {
			if !player.Active || player.ID == actorID {
				continue
			}
			token, err := h.tokens.CreateActionToken(actorID, view.Public.GameID, view.Public.ChatID, uno.Action{
				Type: uno.ChoosePlayer, PlayerID: actorID, TargetID: player.ID, Revision: view.Public.Revision,
			}, h.tokenTTL)
			if err != nil {
				continue
			}
			name := h.renderer.userCache.GetRawNameLang(lang, player.ID)
			results = append(results, &telego.InlineQueryResultArticle{
				Type: "article", ID: token, Title: i18n.T(lang, i18n.InlineSwapWithTitle, name),
				Description:         fmt.Sprintf("%d %s", player.CardCount, i18n.CardWord(lang, player.CardCount)),
				InputMessageContent: &telego.InputTextMessageContent{MessageText: i18n.T(lang, i18n.InlineSwapWithText, name)},
			})
		}
	} else {
		results = append(results, &telego.InlineQueryResultArticle{
			Type: "article", ID: fmt.Sprintf("wait_%s_%d", view.Public.GameID, view.Public.Revision),
			Title:               i18n.T(lang, i18n.InlineWaitingPlayerTitle),
			Description:         i18n.T(lang, i18n.InlineWaitingPlayerDesc, h.renderer.userCache.GetRawNameLang(lang, view.Public.PlayerChooserID)),
			InputMessageContent: &telego.InputTextMessageContent{MessageText: h.renderer.RenderPublicState(lang, view.Public), ParseMode: "HTML"},
		})
	}
	var descriptions []string
	for _, card := range sortHand(view.Hand) {
		descriptions = append(descriptions, CardRepr(lang, card.Card))
	}
	if len(descriptions) > 0 {
		results = append(results, &telego.InlineQueryResultArticle{
			Type: "article", ID: fmt.Sprintf("hand_%s_%d", view.Public.GameID, view.Public.Revision),
			Title: i18n.T(lang, i18n.InlineYourCardsTitle), Description: strings.Join(descriptions, ", "),
			InputMessageContent: &telego.InputTextMessageContent{MessageText: h.renderer.RenderPublicState(lang, view.Public), ParseMode: "HTML"},
		})
	}
	return results
}

// swapBlockResults shows the target's own hand as card stickers during the
// block window. The Skip of the chosen colour is the block control (tap the
// sticker); the remaining cards are grey and the pass sticker permits the swap.
// Everyone else only sees a waiting notice.
func (h *InlineHandler) swapBlockResults(lang i18n.Lang, actorID uno.PlayerID, view game.PlayerGameView, offsetStr string) ([]telego.InlineQueryResult, string) {
	var results []telego.InlineQueryResult
	if view.Public.BlockTargetID != actorID {
		results = append(results, &telego.InlineQueryResultArticle{
			Type:        "article",
			ID:          fmt.Sprintf("wait_%s_%d", view.Public.GameID, view.Public.Revision),
			Title:       i18n.T(lang, i18n.InlineWaitingSwapTitle),
			Description: i18n.T(lang, i18n.InlineWaitingSwapDesc),
			InputMessageContent: &telego.InputTextMessageContent{
				MessageText: h.renderer.RenderPublicState(lang, view.Public),
				ParseMode:   "HTML",
			},
		})
		var descriptions []string
		for _, card := range sortHand(view.Hand) {
			descriptions = append(descriptions, CardRepr(lang, card.Card))
		}
		if len(descriptions) > 0 {
			results = append(results, &telego.InlineQueryResultArticle{
				Type:        "article",
				ID:          fmt.Sprintf("hand_%s_%d", view.Public.GameID, view.Public.Revision),
				Title:       i18n.T(lang, i18n.InlineYourCardsTitle),
				Description: strings.Join(descriptions, ", "),
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: h.renderer.RenderPublicState(lang, view.Public),
					ParseMode:   "HTML",
				},
			})
		}
		return results, ""
	}

	// Handing the cards over is the target's explicit decision and comes first.
	pass, err := h.tokens.CreateActionToken(actorID, view.Public.GameID, view.Public.ChatID, uno.Action{
		Type: uno.PassHand, PlayerID: actorID, Revision: view.Public.Revision,
	}, h.tokenTTL)
	if err == nil {
		results = append(results, &telego.InlineQueryResultCachedSticker{
			Type:          "sticker",
			ID:            pass,
			StickerFileID: Stickers["option_pass"],
			InputMessageContent: &telego.InputTextMessageContent{
				MessageText: i18n.T(lang, i18n.InlinePassHandText),
			},
		})
	}

	sortedHand := sortHand(view.Hand)
	offset := 0
	if offsetStr != "" {
		if cursor, err := h.tokens.GetCursor(offsetStr, actorID); err == nil &&
			cursor.Kind == CursorKindHand && cursor.GameID == view.Public.GameID &&
			cursor.Revision == view.Public.Revision {
			offset = cursor.Offset
		}
	}
	end := offset + 40 // room for the permit sticker under Telegram's 50-result cap
	if end > len(sortedHand) {
		end = len(sortedHand)
	}
	for i := offset; i < end; i++ {
		cv := sortedHand[i]
		if cv.Card.Rank == uno.Skip && cv.Card.Color == view.Public.BlockColor {
			tok, err := h.tokens.CreateActionToken(actorID, view.Public.GameID, view.Public.ChatID, uno.Action{
				Type: uno.BlockSwap, PlayerID: actorID, Revision: view.Public.Revision,
			}, h.tokenTTL)
			if err != nil {
				continue
			}
			results = append(results, &telego.InlineQueryResultCachedSticker{
				Type:          "sticker",
				ID:            tok,
				StickerFileID: GetCardStickerID(cv.Card),
			})
			continue
		}
		results = append(results, &telego.InlineQueryResultCachedSticker{
			Type:          "sticker",
			ID:            fmt.Sprintf("grey_%s_%d", cv.Card.ID, i),
			StickerFileID: GetCardStickerGreyID(cv.Card),
			InputMessageContent: &telego.InputTextMessageContent{
				MessageText: h.renderer.RenderPublicState(lang, view.Public),
				ParseMode:   "HTML",
			},
		})
	}
	nextOffset := ""
	if end < len(sortedHand) {
		if tok, err := h.tokens.CreateCursorToken(actorID, CursorKindHand, view.Public.GameID, view.Public.Revision, end, h.tokenTTL); err == nil {
			nextOffset = tok
		}
	}
	return results, nextOffset
}
