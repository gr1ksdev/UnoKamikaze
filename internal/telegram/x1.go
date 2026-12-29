package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/gr1ksdev/UnoKamikaze/internal/x1"
	"github.com/mymmrac/telego"
)

const (
	x1ChallengeTimeout = 2 * time.Minute
	x1SendTimeout      = 10 * time.Second
)

// x1Challenge remembers where the lobby message was posted so a timeout can
// replace it instead of leaving clickable buttons behind.
type x1Challenge struct {
	ChatID    int64
	MessageID int
}

type x1Tracker struct {
	mu     sync.Mutex
	byGame map[uno.GameID]x1Challenge
}

func newX1Tracker() *x1Tracker { return &x1Tracker{byGame: make(map[uno.GameID]x1Challenge)} }

func (t *x1Tracker) Set(id uno.GameID, chatID int64, messageID int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.byGame[id] = x1Challenge{ChatID: chatID, MessageID: messageID}
}

func (t *x1Tracker) Delete(id uno.GameID) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.byGame, id)
}

func x1Escape(s string) string { return html.EscapeString(s) }

const x1Divider = "━━━━━━━━━━"

func renderX1Challenge(lang i18n.Lang, view game.PublicGameView) (string, *telego.InlineKeyboardMarkup) {
	var text strings.Builder
	text.WriteString(i18n.T(lang, i18n.X1Title) + "\n\n")
	var keyboard [][]telego.InlineKeyboardButton
	switch len(view.Players) {
	case 0:
		text.WriteString(i18n.T(lang, i18n.X1WaitingPlayers))
		keyboard = [][]telego.InlineKeyboardButton{{
			{Text: i18n.T(lang, i18n.BtnX1Join), Style: telego.ButtonStylePrimary, CallbackData: "x1enter_" + string(view.GameID)},
		}}
	case 1:
		text.WriteString(i18n.T(lang, i18n.X1WaitingOpponent, x1Escape(view.Players[0].Name)))
		keyboard = [][]telego.InlineKeyboardButton{{
			{Text: i18n.T(lang, i18n.BtnX1Join), Style: telego.ButtonStylePrimary, CallbackData: "x1enter_" + string(view.GameID)},
		}}
	default:
		text.WriteString(fmt.Sprintf("%s x %s", x1Escape(view.Players[0].Name), x1Escape(view.Players[1].Name)))
		keyboard = [][]telego.InlineKeyboardButton{{
			{Text: i18n.T(lang, i18n.BtnX1Play), Style: telego.ButtonStyleSuccess, CallbackData: "x1play_" + string(view.GameID)},
		}}
	}
	return text.String(), &telego.InlineKeyboardMarkup{InlineKeyboard: keyboard}
}

func renderX1Expired(lang i18n.Lang) string {
	return i18n.T(lang, i18n.X1Title) + "\n\n" + x1Divider + "\n\n" + i18n.T(lang, i18n.X1Expired)
}

func renderX1Started(lang i18n.Lang, names []string) string {
	return i18n.T(lang, i18n.X1Title) + "\n\n" + x1Divider + "\n\n" + i18n.T(lang, i18n.X1Started) + "\n" + x1Escape(strings.Join(names, " x "))
}

func renderX1End(lang i18n.Lang, pair x1.Pair) string {
	var text strings.Builder
	text.WriteString(i18n.T(lang, i18n.X1EndTitle) + "\n\n")
	text.WriteString(x1Divider + "\n\n")
	text.WriteString("<blockquote>")
	if pair.WinsA > pair.WinsB {
		fmt.Fprintf(&text, "🏆 %s: <b>%d</b>\n", x1Escape(pair.NameA), pair.WinsA)
		fmt.Fprintf(&text, "%s: <b>%d</b>", x1Escape(pair.NameB), pair.WinsB)
	} else if pair.WinsB > pair.WinsA {
		fmt.Fprintf(&text, "%s: <b>%d</b>\n", x1Escape(pair.NameA), pair.WinsA)
		fmt.Fprintf(&text, "🏆 %s: <b>%d</b>", x1Escape(pair.NameB), pair.WinsB)
	} else {
		fmt.Fprintf(&text, "%s: <b>%d</b>\n", x1Escape(pair.NameA), pair.WinsA)
		fmt.Fprintf(&text, "%s: <b>%d</b>", x1Escape(pair.NameB), pair.WinsB)
	}
	text.WriteString("</blockquote>")
	return text.String()
}

func richScore(n int64, highlight bool) string {
	if highlight {
		return fmt.Sprintf("<mark><b>%d</b></mark>", n)
	}
	return fmt.Sprintf("<b>%d</b>", n)
}

// renderX1EndRich is the approved RichText version of the end-of-duel card:
// title, divider and a Confronto/Placar table with one player per line.
func renderX1EndRich(lang i18n.Lang, pair x1.Pair) string {
	var text strings.Builder
	text.WriteString("<h2>" + x1Escape(i18n.T(lang, i18n.X1EndTitleRich)) + "</h2><hr/>")
	text.WriteString(fmt.Sprintf(`<table bordered striped><tr><th>%s</th><th>%s</th></tr>`, x1Escape(i18n.T(lang, i18n.X1MatchCol)), x1Escape(i18n.T(lang, i18n.X1ScoreCol))))
	text.WriteString(fmt.Sprintf("<tr><td>%s</td><td align=\"center\">%s</td></tr>", x1Escape(pair.NameA), richScore(pair.WinsA, pair.WinsA > pair.WinsB)))
	text.WriteString(fmt.Sprintf("<tr><td>%s</td><td align=\"center\">%s</td></tr>", x1Escape(pair.NameB), richScore(pair.WinsB, pair.WinsB > pair.WinsA)))
	text.WriteString("</table>")
	return text.String()
}

// renderX1HistoryRich renders one blockquote per duel: names on the first
// line, score below it, divider and footer at the end.
func renderX1HistoryRich(lang i18n.Lang, owner string, opponents []x1.Opponent) string {
	var text strings.Builder
	text.WriteString("<h2>" + x1Escape(i18n.T(lang, i18n.X1HistoryTitleRich)) + "</h2><hr/>")
	for _, o := range opponents {
		fmt.Fprintf(&text, "<blockquote>%s x %s<br/><mark><b>%d</b></mark> x %d</blockquote>",
			x1Escape(owner), x1Escape(o.Name), o.Wins, o.Losses)
	}
	if len(opponents) == 0 {
		text.WriteString("<p>" + x1Escape(i18n.T(lang, i18n.X1HistoryEmpty)) + "</p>")
	}
	text.WriteString("<hr/><footer>" + x1Escape(i18n.T(lang, i18n.X1HistoryFooter)) + "</footer>")
	return text.String()
}

// sendX1Rich sends the approved RichText layout and falls back to a plain
// HTML message when the API or the client refuses the rich format.
func sendX1Rich(ctx context.Context, bot BotAPI, chatID int64, rich, plain string, reply *telego.ReplyParameters) error {
	sendCtx, cancel := context.WithTimeout(ctx, x1SendTimeout)
	_, err := bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
		ChatID:          telego.ChatID{ID: chatID},
		RichMessage:     telego.InputRichMessage{HTML: rich},
		ReplyParameters: reply,
	})
	cancel()
	if err == nil {
		return nil
	}
	sendCtx, cancel = context.WithTimeout(ctx, x1SendTimeout)
	defer cancel()
	_, err = bot.SendMessage(sendCtx, &telego.SendMessageParams{
		ChatID:          telego.ChatID{ID: chatID},
		Text:            plain,
		ParseMode:       telego.ModeHTML,
		ReplyParameters: reply,
	})
	return err
}

func renderX1History(lang i18n.Lang, owner string, opponents []x1.Opponent) string {
	var text strings.Builder
	text.WriteString(i18n.T(lang, i18n.X1HistoryTitle) + "\n\n")
	for _, o := range opponents {
		fmt.Fprintf(&text, "<blockquote>%s x %s\n<b>%d</b> x %d</blockquote>\n\n",
			x1Escape(owner), x1Escape(o.Name), o.Wins, o.Losses)
	}
	if len(opponents) == 0 {
		text.WriteString(i18n.T(lang, i18n.X1HistoryEmpty) + "\n\n")
	}
	text.WriteString(x1Divider + "\n\n<i>" + x1Escape(i18n.T(lang, i18n.X1HistoryFooter)) + "</i>")
	return strings.TrimRight(text.String(), "\n")
}

// editX1Message replaces a lobby message with plain HTML and no buttons.
func editX1Message(ctx context.Context, bot BotAPI, chatID int64, messageID int, text string) {
	empty := &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}}
	_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        text,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: empty,
	})
}
