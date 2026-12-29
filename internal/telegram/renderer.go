package telegram

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

type UserCache struct {
	mu    sync.RWMutex
	users map[uno.PlayerID]string
	order []uno.PlayerID
	limit int
}

func NewUserCache(limit int) *UserCache {
	if limit <= 0 {
		limit = 10000
	}
	return &UserCache{
		users: make(map[uno.PlayerID]string),
		order: make([]uno.PlayerID, 0),
		limit: limit,
	}
}

func (c *UserCache) Put(id uno.PlayerID, firstName, username string) {
	if id <= 0 {
		return
	}
	name := strings.TrimSpace(firstName)
	if username != "" {
		if name == "" {
			name = "@" + username
		} else {
			name = fmt.Sprintf("%s (@%s)", name, username)
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.users[id]; !exists {
		if len(c.users) >= c.limit && len(c.order) > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.users, oldest)
		}
		c.order = append(c.order, id)
	}
	c.users[id] = name
}

// GetRawName is the cached display name, or the English fallback.
// Surfaces with a language use GetRawNameLang so the fallback follows
// the reader instead of staying Portuguese.
func (c *UserCache) GetRawName(id uno.PlayerID) string {
	return c.GetRawNameLang(i18n.Default, id)
}

func (c *UserCache) GetRawNameLang(lang i18n.Lang, id uno.PlayerID) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if name, ok := c.users[id]; ok && name != "" {
		return name
	}
	return i18n.T(lang, i18n.PlayerFallback, int64(id))
}

// CardRepr returns a human-friendly string for a card in lang, e.g.
// "❤️ 7" or the localized wild draw four name.
func CardRepr(lang i18n.Lang, c uno.Card) string {
	colorIcon := ColorIcon(c.Color)
	rankName := RankName(lang, c.Rank)

	if c.Rank >= uno.Wild {
		return rankName
	}
	return fmt.Sprintf("%s %s", colorIcon, rankName)
}

func ColorIcon(color uno.Color) string {
	switch color {
	case uno.Red:
		return "❤️"
	case uno.Blue:
		return "💙"
	case uno.Green:
		return "💚"
	case uno.Yellow:
		return "💛"
	default:
		return "⬛️"
	}
}

func ColorName(lang i18n.Lang, color uno.Color) string {
	switch color {
	case uno.Red:
		return i18n.T(lang, i18n.ColorRed)
	case uno.Blue:
		return i18n.T(lang, i18n.ColorBlue)
	case uno.Green:
		return i18n.T(lang, i18n.ColorGreen)
	case uno.Yellow:
		return i18n.T(lang, i18n.ColorYellow)
	default:
		return i18n.T(lang, i18n.ColorNone)
	}
}

func RankName(lang i18n.Lang, rank uno.Rank) string {
	switch rank {
	case uno.Zero:
		return "0"
	case uno.One:
		return "1"
	case uno.Two:
		return "2"
	case uno.Three:
		return "3"
	case uno.Four:
		return "4"
	case uno.Five:
		return "5"
	case uno.Six:
		return "6"
	case uno.Seven:
		return "7"
	case uno.Eight:
		return "8"
	case uno.Nine:
		return "9"
	case uno.DrawTwo:
		return i18n.T(lang, i18n.RankDrawTwo)
	case uno.Reverse:
		return i18n.T(lang, i18n.RankReverse)
	case uno.Skip:
		return i18n.T(lang, i18n.RankSkip)
	case uno.SwapHands:
		return i18n.T(lang, i18n.RankSwap)
	case uno.Wild:
		return i18n.T(lang, i18n.RankWild)
	case uno.WildDrawFour:
		return i18n.T(lang, i18n.RankWildDrawFour)
	default:
		return "?"
	}
}

type Renderer struct {
	botID     atomic.Int64
	userCache *UserCache
}

func NewRenderer(cache *UserCache) *Renderer {
	if cache == nil {
		cache = NewUserCache(10000)
	}
	return &Renderer{userCache: cache}
}

// SetBotID configures presentation identity after GetMe, before update ingress.
func (r *Renderer) SetBotID(id int64) { r.botID.Store(id) }

// PlayerLink keeps the displayed identity separate from the mention target.
// Events and confirmations must use the resulting view, not the previous turn.
func (r *Renderer) PlayerLink(lang i18n.Lang, id uno.PlayerID, view game.PublicGameView) string {
	name := html.EscapeString(r.userCache.GetRawNameLang(lang, id))
	target := r.botID.Load()
	if target <= 0 {
		return name
	}
	if !view.Closed {
		responsible := uno.PlayerID(0)
		switch view.Phase {
		case uno.TakingTurn:
			responsible = view.CurrentTurn
		case uno.ChoosingPlayer:
			responsible = view.PlayerChooserID
		case uno.ChoosingColor:
			responsible = view.ColorChooserID
		case uno.BlockingSwap:
			// The target was already named publicly when chosen, and the
			// window opens whether or not they hold the Skip, so calling
			// them to decide reveals nothing about their hand. The block
			// card and its colour are still never cited.
			responsible = view.BlockTargetID
		}
		if id > 0 && id == responsible {
			target = int64(id)
		}
	}
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, target, name)
}

// RenderLobby returns formatted text for a newly created or joined lobby.
// It names no players and shows no owner; any joined player may start.
func (r *Renderer) RenderLobby(lang i18n.Lang, view game.PublicGameView) string {
	switch {
	case view.Locked && len(view.Players) >= 2:
		return i18n.T(lang, i18n.LobbyLockedStart, commandName(cmdStart))
	case view.Locked:
		return i18n.T(lang, i18n.LobbyLockedNeedTwo, commandName(cmdStart))
	case len(view.Players) >= 2:
		return i18n.T(lang, i18n.LobbyOpen, commandName(cmdJoin), commandName(cmdStart))
	default:
		return i18n.T(lang, i18n.LobbyOpenNeedTwo, commandName(cmdJoin), commandName(cmdStart))
	}
}

func placementLabel(position int) string {
	switch position {
	case 1:
		return "🥇"
	case 2:
		return "🥈"
	case 3:
		return "🥉"
	default:
		return fmt.Sprintf("%d.", position)
	}
}

func (r *Renderer) renderPlacements(lang i18n.Lang, view game.PublicGameView) string {
	lines := make([]string, 0, len(view.Placements))
	for _, pl := range view.Placements {
		lines = append(lines, fmt.Sprintf("%s %s", placementLabel(pl.Position), r.PlayerLink(lang, pl.PlayerID, view)))
	}
	return strings.Join(lines, "\n")
}

// RenderPublicState displays the next decision and the actual turn sequence,
// starting at the current player and walking in the engine's direction.
// renderClosedState renders the final summary of a finished game.
func (r *Renderer) renderClosedState(lang i18n.Lang, view game.PublicGameView) string {
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, i18n.GameEnded))
	switch view.CloseReason {
	case game.Cancelled:
		sb.WriteString("\n" + i18n.T(lang, i18n.ClosedCancelled))
	case game.Departure:
		sb.WriteString("\n" + i18n.T(lang, i18n.ClosedDeparture))
	}
	if len(view.Placements) > 0 {
		sb.WriteString("\n\n" + r.renderPlacements(lang, view))
	}
	return sb.String()
}

// RenderPublicState renders the detailed public state. It is requested on
// demand; the running flow only announces the action and the next turn.
func (r *Renderer) RenderPublicState(lang i18n.Lang, view game.PublicGameView) string {
	var sb strings.Builder
	if view.Closed || view.Phase == uno.Finished {
		return r.renderClosedState(lang, view)
	}
	if view.TopCard != nil {
		sb.WriteString(i18n.T(lang, i18n.TopCard, CardRepr(lang, *view.TopCard)) + "\n")
		if view.TopCard.Color == uno.NoColor && view.ActiveColor != uno.NoColor {
			sb.WriteString(i18n.T(lang, i18n.ActiveColorLine, ColorIcon(view.ActiveColor), ColorName(lang, view.ActiveColor)) + "\n")
		}
	}
	if view.DrawCounter > 0 {
		sb.WriteString(i18n.T(lang, i18n.DrawAccumulated, view.DrawCounter, i18n.CardWord(lang, view.DrawCounter)) + "\n")
	}
	if len(view.Placements) == 1 {
		sb.WriteString(i18n.T(lang, i18n.PlacementsLabel) + " " + r.renderPlacements(lang, view) + "\n")
	} else if len(view.Placements) > 1 {
		sb.WriteString(i18n.T(lang, i18n.PlacementsTitle) + "\n" + r.renderPlacements(lang, view) + "\n")
	}
	sb.WriteString("\n")
	switch view.Phase {
	case uno.ChoosingPlayer:
		sb.WriteString(i18n.T(lang, i18n.WaitingSwapChoose, r.PlayerLink(lang, view.PlayerChooserID, view)) + "\n")
	case uno.ChoosingColor:
		sb.WriteString(i18n.T(lang, i18n.WaitingColorChoose, r.PlayerLink(lang, view.ColorChooserID, view)) + "\n")
	case uno.BlockingSwap:
		// The target was already named publicly when chosen and the window
		// opens whether or not they hold the Skip, so naming them as the
		// decider reveals nothing about their hand.
		if view.BlockTargetID > 0 {
			sb.WriteString(i18n.T(lang, i18n.WaitingSwapBlock, r.PlayerLink(lang, view.BlockTargetID, view)) + "\n")
		}
	default:
		if view.CurrentTurn > 0 {
			sb.WriteString(i18n.T(lang, i18n.TurnOf, r.PlayerLink(lang, view.CurrentTurn, view)) + "\n")
		}
	}
	if order := r.renderOrder(lang, view, view.CurrentTurn); order != "" {
		sb.WriteString(order)
	}
	return strings.TrimSpace(sb.String())
}

// renderOrder walks the active seats from startAt in the current direction and
// includes each player's public card count. Counts are public information; the
// cards themselves remain private to the inline hand menu.
func (r *Renderer) renderOrder(lang i18n.Lang, view game.PublicGameView, startAt uno.PlayerID) string {
	if len(view.Order) == 0 {
		return ""
	}
	parts := make([]string, 0, len(view.Order))
	start, direction := 0, 1
	if view.Direction < 0 {
		direction = -1
	}
	for i, id := range view.Order {
		if id == startAt {
			start = i
			break
		}
	}
	for step := range view.Order {
		pid := view.Order[(start+step*direction+len(view.Order))%len(view.Order)]
		for _, player := range view.Players {
			if player.ID != pid || !player.Active {
				continue
			}
			text := fmt.Sprintf("%s (%d)", r.PlayerLink(lang, pid, view), player.CardCount)
			if player.CardCount == 1 {
				text += " ⚠️ <b>UNO!</b>"
			}
			parts = append(parts, text)
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "👥 " + strings.Join(parts, " → ")
}

// RenderTurn names the player whose decision is pending. A closed game has no
// pending decision and therefore no turn line.
func (r *Renderer) RenderTurn(lang i18n.Lang, view game.PublicGameView) string {
	if view.Closed {
		return ""
	}
	var responsible uno.PlayerID
	switch view.Phase {
	case uno.ChoosingColor:
		responsible = view.ColorChooserID
	case uno.ChoosingPlayer:
		responsible = view.PlayerChooserID
	case uno.BlockingSwap:
		responsible = view.BlockTurnID
	default:
		responsible = view.CurrentTurn
	}
	if responsible <= 0 {
		return ""
	}
	return i18n.T(lang, i18n.TurnOf, r.PlayerLink(lang, responsible, view))
}

// RenderDecision names the pending decision directly: asking the decider
// already says whose decision it is, so a "Vez de" line would only repeat
// it. It covers wilds and +4s (including a wild flipped as the opening
// card) and every step of the swap flow: choosing the target, choosing
// the colour and the block window. With no decision pending it is just
// the turn line.
func (r *Renderer) RenderDecision(lang i18n.Lang, view game.PublicGameView) string {
	switch {
	case view.Phase == uno.ChoosingColor && view.ColorChooserID > 0:
		return i18n.T(lang, i18n.ChooseColorPrompt, r.PlayerLink(lang, view.ColorChooserID, view))
	case view.Phase == uno.ChoosingPlayer && view.PlayerChooserID > 0:
		return i18n.T(lang, i18n.ChooseSwapPrompt, r.PlayerLink(lang, view.PlayerChooserID, view))
	case view.Phase == uno.BlockingSwap && view.BlockTargetID > 0:
		return i18n.T(lang, i18n.SwapBlockPrompt, r.PlayerLink(lang, view.BlockTargetID, view))
	default:
		return r.RenderTurn(lang, view)
	}
}

// RenderActionConfirmation renders the only message posted for an accepted
// action. The sticker posted by inline mode already shows the card, so the
// confirmation carries just whose decision is next. A bluff challenge has no
// sticker of its own, so its result is announced here instead. A finished game
// shows the final placements.
// RenderSkipNotice announces a penalty skip: who was skipped, how much waiting
// time they have left and whose turn it is. It never carries the top card or
// the order with card counts, which belong exclusively to /state.
func (r *Renderer) RenderSkipNotice(lang i18n.Lang, actorID uno.PlayerID, action uno.Action, outcome game.Outcome) string {
	if outcome.View.Closed || outcome.View.Phase == uno.Finished || outcome.Skip == nil {
		return r.RenderActionConfirmation(lang, actorID, action, outcome)
	}
	seconds := int(outcome.Skip.Remaining.Seconds())
	if outcome.Skip.Remaining > 0 && seconds == 0 {
		seconds = 1
	}
	text := i18n.T(lang, i18n.SkipNotice, r.PlayerLink(lang, outcome.Skip.PlayerID, outcome.View), seconds)
	if turn := r.RenderTurn(lang, outcome.View); turn != "" {
		text += "\n\n" + turn
	}
	return text
}

func (r *Renderer) RenderActionConfirmation(lang i18n.Lang, actorID uno.PlayerID, action uno.Action, outcome game.Outcome) string {
	var prefix string
	if action.Type == uno.CallBluff {
		for _, ev := range outcome.Events {
			if ev.Type != uno.BluffCalled {
				continue
			}
			target := r.PlayerLink(lang, ev.TargetID, outcome.View)
			if ev.Success {
				prefix = i18n.T(lang, i18n.BluffCaught, target, ev.Count)
			} else {
				prefix = i18n.T(lang, i18n.BluffNotCaught, target, r.PlayerLink(lang, actorID, outcome.View), ev.Count)
			}
			break
		}
	}
	if prefix == "" {
		for _, ev := range outcome.Events {
			switch ev.Type {
			case uno.HandsPassed:
				prefix = i18n.T(lang, i18n.HandPassed, r.PlayerLink(lang, ev.PlayerID, outcome.View), r.PlayerLink(lang, ev.TargetID, outcome.View))
			case uno.SwapBlocked:
				prefix = i18n.T(lang, i18n.SwapBlockedMsg, r.PlayerLink(lang, ev.PlayerID, outcome.View))
			case uno.PlayerSkipped:
				if ev.Reason == "block" {
					prefix = i18n.T(lang, i18n.LostTurnBlock, r.PlayerLink(lang, ev.PlayerID, outcome.View))
				}
			}
			if prefix != "" {
				break
			}
		}
	}
	if outcome.View.Closed || outcome.View.Phase == uno.Finished {
		final := r.renderClosedState(lang, outcome.View)
		if prefix == "" {
			return final
		}
		return prefix + "\n\n" + final
	}
	block := r.RenderDecision(lang, outcome.View)
	if outcome.View.DrawCounter > 0 {
		accumulated := i18n.T(lang, i18n.DrawAccumulated, outcome.View.DrawCounter, i18n.CardWord(lang, outcome.View.DrawCounter))
		if block != "" {
			block = accumulated + "\n" + block
		} else {
			block = accumulated
		}
	}
	if prefix == "" {
		return block
	}
	return prefix + "\n\n" + block
}

// RenderHelpLang is /help in the user's language: command list first,
// then how to play with the full rules.
func RenderHelpLang(lang i18n.Lang, botUsername string) string {
	return renderCommands(lang, botUsername) + "\n\n" + renderHowTo(lang, botUsername)
}

func groupRankingSummary(lang i18n.Lang, system groups.RankingSystem) (string, string) {
	switch system {
	case groups.Updated:
		return i18n.T(lang, i18n.RankingPlacementTitle), i18n.T(lang, i18n.RankingPlacementDesc)
	case groups.Legacy:
		fallthrough
	default:
		return i18n.T(lang, i18n.RankingVictoryTitle), i18n.T(lang, i18n.RankingVictoryDesc)
	}
}

func swapStateWord(lang i18n.Lang, on bool) string {
	if on {
		return i18n.T(lang, i18n.StateOn)
	}
	return i18n.T(lang, i18n.StateOff)
}

func swapHandsSummary(lang i18n.Lang, config groups.Config, globalOn bool) (string, string) {
	switch config.SwapHands {
	case groups.SwapOn:
		return i18n.T(lang, i18n.SwapOnTitle), i18n.T(lang, i18n.SwapOnDesc)
	case groups.SwapOff:
		return i18n.T(lang, i18n.SwapOffTitle), i18n.T(lang, i18n.SwapOffDesc)
	default:
		return i18n.T(lang, i18n.SwapInheritTitle, swapStateWord(lang, globalOn)),
			i18n.T(lang, i18n.SwapInheritDesc)
	}
}

// RenderGroupConfig formats the current group configuration for the /settings
// command, including the effective hand-swap state and where it comes from.
func (r *Renderer) RenderGroupConfig(lang i18n.Lang, config groups.Config, globalSwapOn bool) string {
	rankTitle, rankDesc := groupRankingSummary(lang, config.RankingSystem)
	swapTitle, swapDesc := swapHandsSummary(lang, config, globalSwapOn)
	return fmt.Sprintf("%s\n\n"+
		"<blockquote><b>%s</b>\n<i>%s</i></blockquote>\n"+
		"<blockquote><b>%s</b>\n<i>%s</i></blockquote>\n\n%s",
		i18n.T(lang, i18n.SettingsTitle),
		rankTitle, rankDesc, swapTitle, swapDesc,
		i18n.T(lang, i18n.SettingsFooter))
}

// RenderGlobalSwapConfig formats the owner-only /swap panel.
func RenderGlobalSwapConfig(lang i18n.Lang, globalOn bool) string {
	return fmt.Sprintf("%s\n\n<blockquote>%s</blockquote>",
		i18n.T(lang, i18n.GlobalSwapTitle),
		i18n.T(lang, i18n.GlobalSwapBody, swapStateWord(lang, globalOn)))
}

// renderGlobalStats formats the aggregate across every group in the
// user's language. The photo already carries games and wins, so the
// caption keeps only the remaining history; the text fallback has no
// photo and shows all of it.
func renderGlobalStats(lang i18n.Lang, stats ranking.PlayerStats, includeGames bool) string {
	var sb strings.Builder
	sb.WriteString("<b>" + html.EscapeString(i18n.T(lang, i18n.StatsGlobalTitle)) + "</b>\n\n")
	if !stats.HasHistory() {
		sb.WriteString(html.EscapeString(i18n.T(lang, i18n.StatsEmptyGlobal)))
		return sb.String()
	}
	sb.WriteString("<blockquote>")
	if includeGames {
		sb.WriteString(i18n.T(lang, i18n.StatsGames, strconv.FormatInt(stats.Games, 10)+"\n"))
		sb.WriteString(i18n.T(lang, i18n.StatsWins, strconv.FormatInt(stats.Wins, 10)+"\n"))
	}
	sb.WriteString(i18n.T(lang, i18n.StatsPoints, formatScoreLang(lang, stats.System, stats.Score)+"\n"))
	if stats.BestPosition > 0 {
		sb.WriteString(i18n.T(lang, i18n.StatsBest, strconv.Itoa(stats.BestPosition)) + "\n")
	}
	if stats.AvgPosition != "" {
		avg := stats.AvgPosition
		if lang == i18n.EN {
			avg = strings.Replace(avg, ",", ".", 1)
		}
		sb.WriteString(i18n.T(lang, i18n.StatsAvg, avg) + "\n")
	}
	sb.WriteString("</blockquote>\n\n")
	sb.WriteString(html.EscapeString(i18n.T(lang, i18n.StatsGlobalFooter)))
	if !includeGames {
		sb.WriteString(" " + html.EscapeString(i18n.T(lang, i18n.StatsGlobalNoRank)))
	}
	return sb.String()
}

// RenderPlayerStats formats the accumulated history of one player in
// the user's language.
func (r *Renderer) RenderPlayerStats(lang i18n.Lang, stats ranking.PlayerStats, scope string) string {
	if scope == "" {
		return renderGlobalStats(lang, stats, true)
	}
	title := "<b>" + html.EscapeString(i18n.T(lang, i18n.StatsInGroup, scope)) + "</b>\n\n"
	if !stats.HasHistory() {
		return title + html.EscapeString(i18n.T(lang, i18n.StatsEmptyHere))
	}
	var sb strings.Builder
	sb.WriteString(title)
	sb.WriteString(i18n.T(lang, i18n.StatsGames, strconv.FormatInt(stats.Games, 10)+"\n"))
	sb.WriteString(i18n.T(lang, i18n.StatsWins, strconv.FormatInt(stats.Wins, 10)+"\n"))
	sb.WriteString(i18n.T(lang, i18n.StatsPoints, formatScoreLang(lang, stats.System, stats.Score)+"\n"))
	if stats.BestPosition > 0 {
		sb.WriteString(i18n.T(lang, i18n.StatsBest, strconv.Itoa(stats.BestPosition)) + "\n")
	}
	if stats.AvgPosition != "" {
		avg := stats.AvgPosition
		if lang == i18n.EN {
			avg = strings.Replace(avg, ",", ".", 1)
		}
		sb.WriteString(i18n.T(lang, i18n.StatsAvg, avg) + "\n")
	}
	if stats.Rank > 0 && stats.Total > 0 {
		sb.WriteString(i18n.T(lang, i18n.StatsRankPos, strconv.Itoa(stats.Rank), strconv.Itoa(stats.Total)+"\n"))
	}
	return strings.TrimRight(sb.String(), "\n")
}

// RenderStatsCaption carries the stats that do not fit on the photo, in
// the user's language. The card itself shows games and wins; the
// caption keeps the remaining history visible.
func (r *Renderer) RenderStatsCaption(lang i18n.Lang, stats ranking.PlayerStats, scope string) string {
	if scope == "" {
		return renderGlobalStats(lang, stats, false)
	}
	title := "<b>" + html.EscapeString(i18n.T(lang, i18n.StatsInGroup, scope)) + "</b>\n\n"
	if !stats.HasHistory() {
		return title + html.EscapeString(i18n.T(lang, i18n.StatsEmptyHere))
	}
	var sb strings.Builder
	sb.WriteString(title)
	sb.WriteString(i18n.T(lang, i18n.StatsPoints, formatScoreLang(lang, stats.System, stats.Score)+"\n"))
	if stats.BestPosition > 0 {
		sb.WriteString(i18n.T(lang, i18n.StatsBest, strconv.Itoa(stats.BestPosition)) + "\n")
	}
	if stats.AvgPosition != "" {
		avg := stats.AvgPosition
		if lang == i18n.EN {
			avg = strings.Replace(avg, ",", ".", 1)
		}
		sb.WriteString(i18n.T(lang, i18n.StatsAvg, avg) + "\n")
	}
	if stats.Rank > 0 && stats.Total > 0 {
		sb.WriteString(i18n.T(lang, i18n.StatsRankPos, strconv.Itoa(stats.Rank), strconv.Itoa(stats.Total)))
	}
	return strings.TrimRight(sb.String(), "\n")
}

// RenderGroupWelcome formats the introductory message when the bot joins a group.
func (r *Renderer) RenderGroupWelcome(lang i18n.Lang, config groups.Config) string {
	rankLabel := i18n.T(lang, i18n.RankingByVictory)
	if config.RankingSystem == groups.Updated {
		rankLabel = i18n.T(lang, i18n.RankingByPlacement)
	}
	return i18n.T(lang, i18n.GroupWelcomeTitle) + "\n" +
		i18n.T(lang, i18n.GroupWelcomeBody, rankLabel)
}
