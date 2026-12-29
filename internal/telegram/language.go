package telegram

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/assets"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/mymmrac/telego"
)

// LanguageStore persists the language a user picked with the Language
// button in the private /start. There is no /language command: the
// button is the only way to change it (decision 2026-12-29).
type LanguageStore interface {
	UserLanguage(ctx context.Context, userID int64) (string, bool, error)
	SetUserLanguage(ctx context.Context, userID int64, language string) error
}

// resolveLanguage picks the language for one user: the saved choice wins,
// otherwise the Telegram language_code decides, with English as default.
// Only saved choices are cached; detection is cheap and always fresh.
func resolveLanguage(ctx context.Context, store LanguageStore, cache *sync.Map, logger *slog.Logger, user *telego.User) i18n.Lang {
	if user == nil {
		return i18n.Default
	}
	if cache != nil {
		if cached, ok := cache.Load(user.ID); ok {
			if lang, ok := cached.(i18n.Lang); ok {
				return lang
			}
		}
	}
	if store != nil {
		code, found, err := store.UserLanguage(ctx, user.ID)
		if err != nil {
			if logger != nil {
				logger.WarnContext(ctx, "failed to load user language; detecting instead", "user_id", user.ID, "error", err.Error())
			}
		} else if found {
			if lang, ok := i18n.Parse(code); ok {
				if cache != nil {
					cache.Store(user.ID, lang)
				}
				return lang
			}
		}
	}
	return i18n.Detect(user.LanguageCode)
}

func (h *CommandHandler) languageFor(ctx context.Context, user *telego.User) i18n.Lang {
	return resolveLanguage(ctx, h.languages, h.langCache, h.logger, user)
}

func (h *CallbackHandler) languageFor(ctx context.Context, user *telego.User) i18n.Lang {
	return resolveLanguage(ctx, h.languages, h.langCache, h.logger, user)
}

// makeStartButtons is the private /start keyboard: add to a group, how to
// play, commands and language. The help buttons answer with callbacks in
// the user's language; there is no language command.
func makeStartButtons(lang i18n.Lang, botUsername string) *telego.InlineKeyboardMarkup {
	rows := [][]telego.InlineKeyboardButton{}
	if username := strings.TrimPrefix(strings.TrimSpace(botUsername), "@"); username != "" {
		rows = append(rows, []telego.InlineKeyboardButton{{
			Text: i18n.T(lang, i18n.BtnAddGroup),
			URL:  fmt.Sprintf("https://t.me/%s?startgroup=true", username),
		}})
	}
	rows = append(rows,
		[]telego.InlineKeyboardButton{
			{Text: i18n.T(lang, i18n.BtnHowToPlay), CallbackData: "menu_howto"},
			{Text: i18n.T(lang, i18n.BtnCommands), CallbackData: "menu_commands"},
		},
		[]telego.InlineKeyboardButton{
			{Text: i18n.T(lang, i18n.BtnLanguage), CallbackData: "menu_language"},
		},
	)
	return &telego.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// makeLanguageButtons lists the four languages with flags. The current
// language is green (success), the others blue (primary) — Gabriel's
// color rule, same button styles as the group config panel.
func makeLanguageButtons(current i18n.Lang) *telego.InlineKeyboardMarkup {
	row := make([]telego.InlineKeyboardButton, 0, len(i18n.All))
	for _, lang := range i18n.All {
		style := telego.ButtonStylePrimary
		if lang == current {
			style = telego.ButtonStyleSuccess
		}
		row = append(row, telego.InlineKeyboardButton{
			Text:         lang.Flag() + " " + lang.NativeName(),
			Style:        style,
			CallbackData: "lang_" + string(lang),
		})
	}
	return &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{
		row[:2], row[2:],
	}}
}

func mentionOf(botUsername string) string {
	if username := strings.TrimPrefix(strings.TrimSpace(botUsername), "@"); username != "" {
		return "@" + html.EscapeString(username)
	}
	return "@seubot"
}

// renderWelcomeShort is the lean /start greeting: title, one line about
// the bot and how to begin. Full rules live behind the How to play button.
func renderWelcomeShort(lang i18n.Lang) string {
	steps := strings.ReplaceAll(html.EscapeString(i18n.T(lang, i18n.WelcomeSteps)), "\n", "<br/>")
	return fmt.Sprintf("<b>%s</b>\n\n%s\n\n<blockquote>%s</blockquote>",
		html.EscapeString(i18n.T(lang, i18n.WelcomeTitle)),
		html.EscapeString(i18n.T(lang, i18n.WelcomeBody)),
		steps)
}

// renderHowTo is the full how-to-play panel: joining/leaving, the inline
// hand and the complete rules, in the user's language.
func renderHowTo(lang i18n.Lang, botUsername string) string {
	mention := mentionOf(botUsername)
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b>\n\n", html.EscapeString(i18n.T(lang, i18n.HowToTitle)))
	sb.WriteString(i18n.T(lang, i18n.HowToIntro))
	sb.WriteString("\n\n")
	sb.WriteString(i18n.T(lang, i18n.HowToHand, mention, mention))
	sb.WriteString("\n\n<blockquote>")
	fmt.Fprintf(&sb, "<b>%s</b>", html.EscapeString(i18n.T(lang, i18n.RulesTitle)))
	for _, rule := range []i18n.Key{
		i18n.RuleGoal, i18n.RuleCards, i18n.RuleDraw, i18n.RuleEffects,
		i18n.RuleStacking, i18n.RuleBluff, i18n.RuleSwap, i18n.RuleUno,
		i18n.RuleTime, i18n.RuleLimits, i18n.RuleRanking,
	} {
		sb.WriteString("\n")
		sb.WriteString(i18n.T(lang, rule))
	}
	sb.WriteString("</blockquote>")
	return sb.String()
}

// renderCommands is the command list panel in the user's language.
func renderCommands(lang i18n.Lang, botUsername string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b>\n\n<blockquote>", html.EscapeString(i18n.T(lang, i18n.CommandsTitle)))
	fmt.Fprintf(&sb, "<b>/start</b> — %s\n", html.EscapeString(i18n.T(lang, i18n.DescStartPrivate)))
	orders := []commandID{cmdNew, cmdJoin, cmdClose, cmdOpen, cmdStart, cmdState, cmdRanking, cmdStats, cmdLeave, cmdSkip, cmdKick, cmdKill, cmdReset, cmdConfig, cmdImportRanking, cmdX1New, cmdX1Hist, cmdHelp}
	for _, id := range orders {
		fmt.Fprintf(&sb, "<b>%s</b> — %s\n", commandName(id), html.EscapeString(commandDescription(lang, id)))
	}
	sb.WriteString("</blockquote>\n\n")
	example := "/join@" + strings.TrimPrefix(mentionOf(botUsername), "@")
	sb.WriteString(html.EscapeString(i18n.T(lang, i18n.CommandsGroupHint, example)))
	sb.WriteString(" ")
	sb.WriteString(html.EscapeString(i18n.T(lang, i18n.CommandsPrivateHint)))
	sb.WriteString("\n\n")
	sb.WriteString(html.EscapeString(i18n.T(lang, i18n.HelpFooter)))
	return sb.String()
}

const startRichSendLimit = 10 * time.Second

// handlePrivateStart sends the rich /start: cover photo on top, lean
// welcome below and the help buttons. If the rich send is refused for
// any reason, the same greeting goes as plain text with the same
// buttons: the photo never blocks /start.
func (h *CommandHandler) handlePrivateStart(ctx context.Context, msg *telego.Message) {
	lang := h.languageFor(ctx, msg.From)
	h.sendStart(ctx, msg.Chat.ID, lang)
}

func (h *CommandHandler) sendStart(ctx context.Context, chatID int64, lang i18n.Lang) {
	buttons := makeStartButtons(lang, h.botUsername)
	body := renderWelcomeShort(lang)
	richHTML := `<img src="tg://photo?id=thumb"/>` +
		strings.ReplaceAll(body, "\n", "<br/>")

	sendCtx, cancel := context.WithTimeout(ctx, startRichSendLimit)
	_, err := h.bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
		ChatID: telego.ChatID{ID: chatID},
		RichMessage: telego.InputRichMessage{
			HTML: richHTML,
			Media: []telego.InputRichMessageMedia{{
				ID: "thumb",
				Media: &telego.InputMediaPhoto{
					Type:  "photo",
					Media: telego.InputFile{File: namedBytes{Reader: bytes.NewReader(assets.StartThumb), name: "thumb.jpg"}},
				},
			}},
		},
		ReplyParameters: replyParameters(ctx),
		ReplyMarkup:     buttons,
	})
	cancel()
	if err == nil {
		return
	}
	h.logger.WarnContext(ctx, "start rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	fallbackCtx, cancelFallback := context.WithTimeout(ctx, startRichSendLimit)
	defer cancelFallback()
	h.reply(fallbackCtx, chatID, body, buttons)
}

// handleMenuCallback answers the /start help buttons in private chat:
// how to play, commands and the language picker.
func (h *CallbackHandler) handleMenuCallback(ctx context.Context, cq *telego.CallbackQuery, action string) {
	chat := cq.Message.GetChat()
	lang := h.languageFor(ctx, &cq.From)
	answer := func(text string) {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            text,
		})
	}
	send := func(text string, markup *telego.InlineKeyboardMarkup) {
		params := &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: chat.ID},
			Text:      text,
			ParseMode: "HTML",
		}
		if markup != nil {
			params.ReplyMarkup = markup
		}
		if _, err := h.bot.SendMessage(ctx, params); err != nil {
			h.logger.WarnContext(ctx, "failed to send menu panel", "chat_id", chat.ID, "error", err.Error())
		}
	}

	switch action {
	case "howto":
		answer("")
		send(renderHowTo(lang, h.botUsername), nil)
	case "commands":
		answer("")
		send(renderCommands(lang, h.botUsername), nil)
	case "language":
		answer("")
		send(fmt.Sprintf("<b>%s</b>\n\n%s",
			html.EscapeString(i18n.T(lang, i18n.LanguageTitle)),
			html.EscapeString(i18n.T(lang, i18n.LanguagePrompt))),
			makeLanguageButtons(lang))
	default:
		answer("")
	}
}

// handleLanguageCallback saves the language picked in the picker and
// re-sends /start in the new language so the change is visible at once.
func (h *CallbackHandler) handleLanguageCallback(ctx context.Context, cq *telego.CallbackQuery, code string) {
	lang, ok := i18n.Parse(code)
	if !ok {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
		return
	}
	if h.languages != nil {
		if err := h.languages.SetUserLanguage(ctx, cq.From.ID, string(lang)); err != nil {
			h.logger.WarnContext(ctx, "failed to save user language", "user_id", cq.From.ID, "error", err.Error())
		}
	}
	if h.langCache != nil {
		h.langCache.Store(cq.From.ID, lang)
	}
	_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: cq.ID,
		Text:            i18n.T(lang, i18n.LanguageChanged),
	})
	if cq.Message != nil && h.startSender != nil {
		h.startSender(ctx, cq.Message.GetChat().ID, lang)
	}
}
