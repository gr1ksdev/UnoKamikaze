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
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

// LanguageStore persists the language a user picked with the Language
// button in the private /start. There is no /language command: the
// button is the only way to change it (decision 2026-12-29). Only a
// manual pick is ever saved; automatic detection from the Telegram
// language_code is resolved fresh on every message and never persisted,
// so changing the Telegram app language changes the bot texts for
// everyone who never picked manually. There is no Automatic button:
// automatic detection is the hidden default until a manual pick exists.
type LanguageStore interface {
	UserLanguage(ctx context.Context, userID int64) (string, bool, error)
	SetUserLanguage(ctx context.Context, userID int64, language string) error
}

// seenLanguages remembers the last Telegram language_code detected
// per user, bounded like the name cache so a long-lived bot does not
// grow it forever. It is memory only, never persisted.
type seenLanguages struct {
	mu    sync.Mutex
	langs map[int64]i18n.Lang
	order []int64
	limit int
}

func newSeenLanguages() *seenLanguages {
	return &seenLanguages{langs: make(map[int64]i18n.Lang), limit: 10000}
}

func (s *seenLanguages) Store(userID int64, lang i18n.Lang) {
	if s == nil || userID <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.langs[userID]; !exists {
		if len(s.langs) >= s.limit && len(s.order) > 0 {
			oldest := s.order[0]
			s.order = s.order[1:]
			delete(s.langs, oldest)
		}
		s.order = append(s.order, userID)
	}
	s.langs[userID] = lang
}

func (s *seenLanguages) Load(userID int64) (i18n.Lang, bool) {
	if s == nil {
		return i18n.Default, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lang, ok := s.langs[userID]
	return lang, ok
}

// Group language rule (phase B, 2026-12-29): a group gets one message
// for everyone, so it follows whoever triggered it — the player who
// played, joined, started, configured. System messages with no actor
// (auto-skip, swap-window expiry, end-of-game points and ranking, duel
// expiry) follow the player who must act next, or the winner when the
// game is over. The inline hand is individual and always follows its
// own player. Everywhere the saved manual choice wins; without one,
// the current Telegram language_code decides, English by default.
//
// resolveLanguage picks the language for one user: the saved manual
// choice wins, otherwise the Telegram language_code decides, with
// English as default. Only saved choices are cached; detection is cheap
// and always fresh, so an app-language change takes effect at once.
// The last detected language is remembered in seen (never persisted),
// so a later system message can follow a player who is not the actor
// of the current update; after a restart that memory is empty and the
// saved choice or English decides until the player interacts again.
func resolveLanguage(ctx context.Context, store LanguageStore, cache *sync.Map, seen *seenLanguages, logger *slog.Logger, user *telego.User) i18n.Lang {
	if user == nil {
		return i18n.Default
	}
	if seen != nil && user.ID > 0 && strings.TrimSpace(user.LanguageCode) != "" {
		seen.Store(user.ID, i18n.Detect(user.LanguageCode))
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
	return resolveLanguage(ctx, h.languages, h.langCache, h.seenLangs, h.logger, user)
}

func (h *CallbackHandler) languageFor(ctx context.Context, user *telego.User) i18n.Lang {
	return resolveLanguage(ctx, h.languages, h.langCache, h.seenLangs, h.logger, user)
}

func (h *InlineHandler) languageFor(ctx context.Context, user *telego.User) i18n.Lang {
	return resolveLanguage(ctx, h.languages, h.langCache, h.seenLangs, h.logger, user)
}

// resolveLanguageByID picks the language for a player who is not the
// actor of the current update (system messages): saved manual choice
// first, then the last language_code seen from them, English default.
func resolveLanguageByID(ctx context.Context, store LanguageStore, cache *sync.Map, seen *seenLanguages, logger *slog.Logger, userID int64) i18n.Lang {
	if userID <= 0 {
		return i18n.Default
	}
	if cache != nil {
		if cached, ok := cache.Load(userID); ok {
			if lang, ok := cached.(i18n.Lang); ok {
				return lang
			}
		}
	}
	if store != nil {
		code, found, err := store.UserLanguage(ctx, userID)
		if err != nil {
			if logger != nil {
				logger.WarnContext(ctx, "failed to load user language; using last seen instead", "user_id", userID, "error", err.Error())
			}
		} else if found {
			if lang, ok := i18n.Parse(code); ok {
				if cache != nil {
					cache.Store(userID, lang)
				}
				return lang
			}
		}
	}
	if lang, ok := seen.Load(userID); ok {
		return lang
	}
	return i18n.Default
}

func (h *CommandHandler) languageForID(ctx context.Context, userID int64) i18n.Lang {
	return resolveLanguageByID(ctx, h.languages, h.langCache, h.seenLangs, h.logger, userID)
}

func (b *Bot) languageForID(ctx context.Context, userID int64) i18n.Lang {
	return resolveLanguageByID(ctx, b.languages, b.langCache, b.seenLangs, b.logger, userID)
}

// The actor's language travels in the context from the entry point
// (message, callback, inline query, chosen result) to every reply it
// triggers, so handlers never re-resolve or guess. System messages
// put the next player's (or winner's) language in the context instead.
type languageCtxKey struct{}

func withLanguage(ctx context.Context, lang i18n.Lang) context.Context {
	return context.WithValue(ctx, languageCtxKey{}, lang)
}

func langFrom(ctx context.Context) i18n.Lang {
	if lang, ok := ctx.Value(languageCtxKey{}).(i18n.Lang); ok && lang != "" {
		return lang
	}
	return i18n.Default
}

// responsiblePlayer is whose decision a view is waiting on, or 0.
func responsiblePlayer(view game.PublicGameView) uno.PlayerID {
	switch view.Phase {
	case uno.ChoosingColor:
		return view.ColorChooserID
	case uno.ChoosingPlayer:
		return view.PlayerChooserID
	case uno.BlockingSwap:
		return view.BlockTargetID
	default:
		return view.CurrentTurn
	}
}

// makeStartButtons is the private /start keyboard: add to a group, how to
// play, commands and language. The help buttons edit the /start message
// itself; there is no language command.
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

// makeBackButton returns to the /start panel by editing the same
// message. Danger (red), as Gabriel asked on 2026-12-29.
func makeBackButton(lang i18n.Lang) *telego.InlineKeyboardMarkup {
	return &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{
		{{Text: i18n.T(lang, i18n.BtnBack), Style: telego.ButtonStyleDanger, CallbackData: "menu_back"}},
	}}
}

// makeLanguageButtons lists only the four languages with flags. The
// current language is green (success), the others blue (primary) —
// Gabriel's color rule. Automatic detection stays the hidden default
// until a manual pick exists; there is no Automatic button (removed
// 2026-12-29 at his request).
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
		{{Text: i18n.T(current, i18n.BtnBack), Style: telego.ButtonStyleDanger, CallbackData: "menu_back"}},
	}}
}

func mentionOf(botUsername string) string {
	if username := strings.TrimPrefix(strings.TrimSpace(botUsername), "@"); username != "" {
		return "@" + html.EscapeString(username)
	}
	return "@seubot"
}

// renderWelcomeShort is the lean /start greeting as plain HTML text:
// title, one line about the bot and how to begin. It is the fallback
// body when the rich send is refused.
func renderWelcomeShort(lang i18n.Lang) string {
	steps := strings.ReplaceAll(html.EscapeString(i18n.T(lang, i18n.WelcomeSteps)), "\n", "<br/>")
	return fmt.Sprintf("<b>%s</b>\n\n%s\n\n<blockquote>%s</blockquote>",
		html.EscapeString(i18n.T(lang, i18n.WelcomeTitle)),
		html.EscapeString(i18n.T(lang, i18n.WelcomeBody)),
		steps)
}

// renderWelcomeRich is the /start rich body under the cover photo.
// Blocks only, no blank-line padding: the earlier <br/><br/> between
// paragraphs stacked with block margins into a huge empty gap in the
// client (Gabriel's screenshot, 2026-12-29).
func renderWelcomeRich(lang i18n.Lang) string {
	steps := strings.ReplaceAll(html.EscapeString(i18n.T(lang, i18n.WelcomeSteps)), "\n", "<br/>")
	return fmt.Sprintf(`<img src="tg://photo?id=thumb"/><h2>%s</h2><p>%s</p><blockquote>%s</blockquote>`,
		html.EscapeString(i18n.T(lang, i18n.WelcomeTitle)),
		html.EscapeString(i18n.T(lang, i18n.WelcomeBody)),
		steps)
}

// renderHowToRich is the how-to-play panel as a rich message with
// collapsible sections, as approved in the sketch: special cards,
// house rules and ranking/points fold away until tapped.
func renderHowToRich(lang i18n.Lang, botUsername string) string {
	mention := mentionOf(botUsername)
	section := func(titleKey i18n.Key, rules ...i18n.Key) string {
		var sb strings.Builder
		fmt.Fprintf(&sb, "<details><summary><b>%s</b></summary>",
			html.EscapeString(i18n.T(lang, titleKey)))
		for _, rule := range rules {
			fmt.Fprintf(&sb, "<p>%s</p>", i18n.T(lang, rule))
		}
		sb.WriteString("</details>")
		return sb.String()
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<h2>%s</h2>", html.EscapeString(i18n.T(lang, i18n.HowToTitle)))
	fmt.Fprintf(&sb, "<p>%s</p>", i18n.T(lang, i18n.HowToIntro))
	fmt.Fprintf(&sb, "<p>%s</p>", i18n.T(lang, i18n.HowToHand, mention, mention))
	fmt.Fprintf(&sb, "<p>%s</p>", i18n.T(lang, i18n.RuleGoal))
	fmt.Fprintf(&sb, "<p>%s</p>", i18n.T(lang, i18n.RuleCards))
	sb.WriteString(section(i18n.HowToSpecialTitle, i18n.RuleEffects, i18n.RuleSwap))
	sb.WriteString(section(i18n.HowToHouseTitle,
		i18n.RuleDraw, i18n.RuleStacking, i18n.RuleBluff, i18n.RuleUno,
		i18n.RuleTime, i18n.RuleLimits))
	sb.WriteString(section(i18n.HowToRankingTitle, i18n.RuleRanking))
	return sb.String()
}

// renderHowTo is the plain-text how-to panel, kept for /help and as the
// edit fallback when the rich format is refused.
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

var groupCommandOrder = []commandID{
	cmdNew, cmdJoin, cmdStart, cmdClose, cmdOpen, cmdState, cmdRanking,
	cmdStats, cmdLeave, cmdSkip, cmdKick, cmdKill, cmdReset, cmdConfig,
	cmdImportRanking, cmdX1New, cmdX1Hist, cmdHelp,
}

// renderCommandsRich is the command list panel as a rich message, one
// command per line, group and private separated as in the sketch.
// Commands stay plain text, never <code>: Telegram only makes a
// /command tappable outside code blocks (Gabriel, 2026-12-29).
func renderCommandsRich(lang i18n.Lang, botUsername string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<h2>%s</h2>", html.EscapeString(i18n.T(lang, i18n.CommandsTitle)))
	fmt.Fprintf(&sb, "<h3>%s</h3><ul>", html.EscapeString(i18n.T(lang, i18n.CommandsGroupTitle)))
	for _, id := range groupCommandOrder {
		fmt.Fprintf(&sb, "<li>%s — %s</li>",
			commandName(id), html.EscapeString(commandDescription(lang, id)))
	}
	sb.WriteString("</ul>")
	fmt.Fprintf(&sb, "<h3>%s</h3><ul>", html.EscapeString(i18n.T(lang, i18n.CommandsPrivateTitle)))
	fmt.Fprintf(&sb, "<li>/start — %s</li>", html.EscapeString(i18n.T(lang, i18n.DescStartPrivate)))
	for _, id := range []commandID{cmdRanking, cmdStats, cmdX1Hist, cmdHelp} {
		fmt.Fprintf(&sb, "<li>%s — %s</li>",
			commandName(id), html.EscapeString(commandDescription(lang, id)))
	}
	sb.WriteString("</ul>")
	example := "/join@" + strings.TrimPrefix(mentionOf(botUsername), "@")
	fmt.Fprintf(&sb, "<p>%s %s</p>",
		html.EscapeString(i18n.T(lang, i18n.CommandsGroupHint, example)),
		html.EscapeString(i18n.T(lang, i18n.CommandsPrivateHint)))
	fmt.Fprintf(&sb, "<p>%s</p>", html.EscapeString(i18n.T(lang, i18n.HelpFooter)))
	return sb.String()
}

// renderCommands is the plain-text command list, kept for /help and as
// the edit fallback.
func renderCommands(lang i18n.Lang, botUsername string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b>\n\n<blockquote>", html.EscapeString(i18n.T(lang, i18n.CommandsTitle)))
	fmt.Fprintf(&sb, "<b>/start</b> — %s\n", html.EscapeString(i18n.T(lang, i18n.DescStartPrivate)))
	for _, id := range groupCommandOrder {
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

// renderHelpRich is /help as a rich message with collapsible sections:
// the old plain help was one long wall of text (Gabriel, 2026-12-29).
// Commands inside the folded section stay plain text (no <code>) so
// Telegram keeps them tappable.
// Commands, how to play, special cards, house rules and ranking each
// fold away until tapped, in the user's language.
func renderHelpRich(lang i18n.Lang, botUsername string) string {
	mention := mentionOf(botUsername)
	section := func(title string, body string) string {
		return "<details><summary><b>" + html.EscapeString(title) + "</b></summary>" + body + "</details>"
	}
	paragraphs := func(keys ...i18n.Key) string {
		var sb strings.Builder
		for _, key := range keys {
			fmt.Fprintf(&sb, "<p>%s</p>", i18n.T(lang, key))
		}
		return sb.String()
	}
	var commands strings.Builder
	fmt.Fprintf(&commands, "<h3>%s</h3><ul>", html.EscapeString(i18n.T(lang, i18n.CommandsGroupTitle)))
	for _, id := range groupCommandOrder {
		fmt.Fprintf(&commands, "<li>%s — %s</li>",
			commandName(id), html.EscapeString(commandDescription(lang, id)))
	}
	commands.WriteString("</ul>")
	fmt.Fprintf(&commands, "<h3>%s</h3><ul>", html.EscapeString(i18n.T(lang, i18n.CommandsPrivateTitle)))
	fmt.Fprintf(&commands, "<li>/start — %s</li>", html.EscapeString(i18n.T(lang, i18n.DescStartPrivate)))
	for _, id := range []commandID{cmdRanking, cmdStats, cmdX1Hist, cmdHelp} {
		fmt.Fprintf(&commands, "<li>%s — %s</li>",
			commandName(id), html.EscapeString(commandDescription(lang, id)))
	}
	commands.WriteString("</ul>")
	example := "/join@" + strings.TrimPrefix(mention, "@")
	fmt.Fprintf(&commands, "<p>%s %s</p>",
		html.EscapeString(i18n.T(lang, i18n.CommandsGroupHint, example)),
		html.EscapeString(i18n.T(lang, i18n.CommandsPrivateHint)))

	var howto strings.Builder
	fmt.Fprintf(&howto, "<p>%s</p>", i18n.T(lang, i18n.HowToIntro))
	fmt.Fprintf(&howto, "<p>%s</p>", i18n.T(lang, i18n.HowToHand, mention, mention))
	howto.WriteString(paragraphs(i18n.RuleGoal, i18n.RuleCards))

	var sb strings.Builder
	fmt.Fprintf(&sb, "<h2>%s</h2><p>%s</p>",
		html.EscapeString(i18n.T(lang, i18n.HelpTitle)),
		html.EscapeString(i18n.T(lang, i18n.HelpIntro)))
	sb.WriteString(section(i18n.T(lang, i18n.CommandsTitle), commands.String()))
	sb.WriteString(section(i18n.T(lang, i18n.HowToTitle), howto.String()))
	sb.WriteString(section(i18n.T(lang, i18n.HowToSpecialTitle), paragraphs(i18n.RuleEffects, i18n.RuleSwap)))
	sb.WriteString(section(i18n.T(lang, i18n.HowToHouseTitle),
		paragraphs(i18n.RuleDraw, i18n.RuleStacking, i18n.RuleBluff, i18n.RuleUno, i18n.RuleTime, i18n.RuleLimits)))
	sb.WriteString(section(i18n.T(lang, i18n.HowToRankingTitle), paragraphs(i18n.RuleRanking)))
	fmt.Fprintf(&sb, "<p>%s</p>", html.EscapeString(i18n.T(lang, i18n.HelpFooter)))
	return sb.String()
}

// handleHelp sends /help rich with collapsible sections in the user's
// language; if the rich send is refused, the same help goes as plain
// text once — never duplicated.
func (h *CommandHandler) handleHelp(ctx context.Context, chatID int64, lang i18n.Lang) {
	sendCtx, cancel := context.WithTimeout(ctx, startRichSendLimit)
	defer cancel()
	_, err := h.bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
		ChatID:          telego.ChatID{ID: chatID},
		RichMessage:     telego.InputRichMessage{HTML: renderHelpRich(lang, h.botUsername)},
		ReplyParameters: replyParameters(ctx),
	})
	if err == nil {
		return
	}
	h.logger.WarnContext(ctx, "help rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	h.reply(ctx, chatID, RenderHelpLang(lang, h.botUsername), nil)
}

// renderLanguageRich is the language picker panel as a rich message.
func renderLanguageRich(lang i18n.Lang) string {
	return fmt.Sprintf("<h2>%s</h2><p>%s</p>",
		html.EscapeString(i18n.T(lang, i18n.LanguageTitle)),
		html.EscapeString(i18n.T(lang, i18n.LanguagePrompt)))
}

func renderLanguageText(lang i18n.Lang) string {
	return fmt.Sprintf("<b>%s</b>\n\n%s",
		html.EscapeString(i18n.T(lang, i18n.LanguageTitle)),
		html.EscapeString(i18n.T(lang, i18n.LanguagePrompt)))
}

const startRichSendLimit = 10 * time.Second

// thumbFileCache remembers the file_id Telegram assigned to the /start
// cover photo. Uploading the image bytes on every /start was the whole
// 8–10s delay Gabriel measured (the rich ranking, with no media, was
// fast): the multipart upload plus Telegram's media processing ran on
// each send. After the first upload the photo is referenced by file_id
// and the send is a plain JSON request, like the ranking.
type thumbFileCache struct {
	mu     sync.Mutex
	fileID string
}

func (c *thumbFileCache) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fileID
}

func (c *thumbFileCache) set(fileID string) {
	if fileID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fileID = fileID
}

func (c *thumbFileCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fileID = ""
}

// startThumbCache is process-wide: one bot, one cover photo. A restart
// pays one upload again, then every /start reuses the file_id.
var startThumbCache = &thumbFileCache{}

// thumbMedia builds the rich-message media entry for the cover photo:
// by cached file_id when known, uploading the embedded bytes otherwise.
func thumbMedia(cache *thumbFileCache) telego.InputRichMessageMedia {
	photo := &telego.InputMediaPhoto{Type: "photo"}
	if fileID := cache.get(); fileID != "" {
		photo.Media = telego.InputFile{FileID: fileID}
	} else {
		photo.Media = telego.InputFile{File: namedBytes{
			Reader: bytes.NewReader(assets.StartThumb), name: "thumb.jpg",
		}}
	}
	return telego.InputRichMessageMedia{ID: "thumb", Media: photo}
}

// thumbFileID extracts the largest cover-photo file_id from a sent or
// edited rich message, so the next /start can reuse it.
func thumbFileID(message *telego.Message) string {
	if message == nil || message.RichMessage == nil {
		return ""
	}
	for _, block := range message.RichMessage.Blocks {
		photo, ok := block.(*telego.RichBlockPhoto)
		if !ok || len(photo.Photo) == 0 {
			continue
		}
		return photo.Photo[len(photo.Photo)-1].FileID
	}
	return ""
}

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

	send := func() (*telego.Message, error) {
		sendCtx, cancel := context.WithTimeout(ctx, startRichSendLimit)
		defer cancel()
		return h.bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
			ChatID: telego.ChatID{ID: chatID},
			RichMessage: telego.InputRichMessage{
				HTML:  renderWelcomeRich(lang),
				Media: []telego.InputRichMessageMedia{thumbMedia(startThumbCache)},
			},
			ReplyParameters: replyParameters(ctx),
			ReplyMarkup:     buttons,
		})
	}

	message, err := send()
	if err != nil && startThumbCache.get() != "" {
		// A stale file_id (Telegram forgot the file) must not break
		// /start: forget it and retry once with a fresh upload.
		startThumbCache.clear()
		message, err = send()
	}
	if err == nil {
		startThumbCache.set(thumbFileID(message))
		return
	}
	h.logger.WarnContext(ctx, "start rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	fallbackCtx, cancelFallback := context.WithTimeout(ctx, startRichSendLimit)
	defer cancelFallback()
	h.reply(fallbackCtx, chatID, body, buttons)
}

// editPanel edits the /start message itself into a rich panel. The
// parent message is never duplicated: if the rich edit is refused, the
// same message is edited to the plain-text panel instead.
func (h *CallbackHandler) editPanel(ctx context.Context, cq *telego.CallbackQuery, richHTML, text string, markup *telego.InlineKeyboardMarkup, withThumb bool) {
	chat := cq.Message.GetChat()
	rich := telego.InputRichMessage{HTML: richHTML}
	if withThumb {
		rich.Media = []telego.InputRichMessageMedia{thumbMedia(startThumbCache)}
	}
	edit := func() (*telego.Message, error) {
		editCtx, cancel := context.WithTimeout(ctx, startRichSendLimit)
		defer cancel()
		return h.bot.EditMessageText(editCtx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chat.ID},
			MessageID:   cq.Message.GetMessageID(),
			RichMessage: &rich,
			ReplyMarkup: markup,
		})
	}
	message, err := edit()
	if err != nil && withThumb && startThumbCache.get() != "" {
		startThumbCache.clear()
		rich.Media = []telego.InputRichMessageMedia{thumbMedia(startThumbCache)}
		message, err = edit()
	}
	if err == nil {
		if withThumb {
			startThumbCache.set(thumbFileID(message))
		}
		return
	}
	h.logger.WarnContext(ctx, "menu rich edit failed, falling back to text edit",
		"chat_id", chat.ID, "error", err.Error())
	editCtx, cancel := context.WithTimeout(ctx, startRichSendLimit)
	defer cancel()
	if _, err := h.bot.EditMessageText(editCtx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chat.ID},
		MessageID:   cq.Message.GetMessageID(),
		Text:        text,
		ParseMode:   "HTML",
		ReplyMarkup: markup,
	}); err != nil {
		h.logger.WarnContext(ctx, "menu text edit failed", "chat_id", chat.ID, "error", err.Error())
	}
}

// editStartPanel returns the parent message to the /start panel in lang.
func (h *CallbackHandler) editStartPanel(ctx context.Context, cq *telego.CallbackQuery, lang i18n.Lang) {
	h.editPanel(ctx, cq, renderWelcomeRich(lang), renderWelcomeShort(lang),
		makeStartButtons(lang, h.botUsername), true)
}

// handleMenuCallback answers the /start help buttons in private chat by
// editing the /start message itself into the rich panel: how to play,
// commands, the language picker and back.
func (h *CallbackHandler) handleMenuCallback(ctx context.Context, cq *telego.CallbackQuery, action string) {
	answer := func() {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
	}
	if cq.Message == nil {
		answer()
		return
	}
	lang := langFrom(ctx)
	answer()
	switch action {
	case "howto":
		h.editPanel(ctx, cq, renderHowToRich(lang, h.botUsername),
			renderHowTo(lang, h.botUsername), makeBackButton(lang), false)
	case "commands":
		h.editPanel(ctx, cq, renderCommandsRich(lang, h.botUsername),
			renderCommands(lang, h.botUsername), makeBackButton(lang), false)
	case "language":
		h.editPanel(ctx, cq, renderLanguageRich(lang), renderLanguageText(lang),
			makeLanguageButtons(lang), false)
	case "back":
		h.editStartPanel(ctx, cq, lang)
	}
}

// handleLanguageCallback saves the language picked in the picker and edits
// the parent message back to /start in the effective language, so the
// change is visible at once without a new message.
func (h *CallbackHandler) handleLanguageCallback(ctx context.Context, cq *telego.CallbackQuery, code string) {
	answer := func(text string) {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            text,
		})
	}
	lang, ok := i18n.Parse(code)
	if !ok {
		answer("")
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
	answer(i18n.T(lang, i18n.LanguageChanged))
	if cq.Message != nil {
		h.editStartPanel(ctx, cq, lang)
	}
}
