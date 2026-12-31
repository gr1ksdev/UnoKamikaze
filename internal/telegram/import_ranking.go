package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

const importDBTimeout = 10 * time.Second

func observeGroupUserWithCache(
	ctx context.Context,
	groupConfigs groups.Repository,
	knownUsers groups.UserRepository,
	cache *observedUserCache,
	ensuredChats *sync.Map,
	chatID int64,
	user *telego.User,
) {
	if knownUsers == nil || user == nil || user.ID <= 0 || user.IsBot || chatID == 0 {
		return
	}
	name := observedName(*user)
	if cache != nil && cache.IsCurrent(chatID, user.ID, name, user.Username) {
		return
	}
	if groupConfigs != nil && ensuredChats != nil {
		if _, ok := ensuredChats.Load(chatID); !ok {
			if _, err := groupConfigs.GetOrCreateGroupConfig(ctx, chatID); err != nil {
				return
			}
			ensuredChats.Store(chatID, struct{}{})
		}
	}
	err := knownUsers.ObserveGroupUser(ctx, groups.KnownUser{
		ChatID:      chatID,
		UserID:      user.ID,
		DisplayName: name,
		Username:    user.Username,
		LastSeenAt:  time.Now().UTC(),
	})
	if err == nil && cache != nil {
		cache.Mark(chatID, user.ID, name, user.Username)
	}
}

func extractImportCommandPayload(text string) string {
	trimmedLeft := strings.TrimLeft(text, " \t\r\n")
	if !strings.HasPrefix(trimmedLeft, "/") {
		return ""
	}
	idx := strings.IndexAny(trimmedLeft, " \t\r\n")
	if idx < 0 {
		return ""
	}
	rest := trimmedLeft[idx:]
	rest = strings.TrimLeft(rest, " \t")
	rest = strings.TrimPrefix(rest, "\r\n")
	rest = strings.TrimPrefix(rest, "\n")
	rest = strings.TrimPrefix(rest, "\r")
	return strings.TrimRight(rest, " \t\r\n")
}

func importCommandHint(botUsername string) string {
	cmd := "/importranking"
	if botUsername != "" {
		cmd += "@" + botUsername
	}
	return cmd
}

func hasActiveGroupGame(ctx context.Context, svc *game.Service, chatID game.ChatID) bool {
	if svc == nil || chatID == 0 {
		return false
	}
	summary, err := svc.FindChatGame(ctx, chatID)
	return err == nil && summary.Phase != uno.Finished
}

// checkGroupAdmin reports whether the user may administer the group for
// ranking-import purposes: a group administrator/creator, or the
// configured bot owner (OWNER_ID) in any group.
func checkGroupAdmin(ctx context.Context, bot BotAPI, chatID, userID, ownerID int64) (bool, error) {
	if chatID == 0 || userID <= 0 {
		return false, errors.New("invalid admin check")
	}
	if isBotOwner(ownerID, userID) {
		return true, nil
	}
	if bot == nil {
		return false, errors.New("invalid admin check")
	}
	roleCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	member, err := bot.GetChatMember(roleCtx, &telego.GetChatMemberParams{
		ChatID: telego.ChatID{ID: chatID},
		UserID: userID,
	})
	if err != nil || member == nil {
		return false, err
	}
	status := member.MemberStatus()
	return status == telego.MemberStatusCreator || status == telego.MemberStatusAdministrator, nil
}

func (h *CommandHandler) handleImportRanking(ctx context.Context, msg *telego.Message) {
	if msg == nil || msg.From == nil {
		return
	}
	chatID := msg.Chat.ID
	if h.rankingImports == nil || h.groupConfigs == nil {
		h.reply(ctx, chatID, "❌ Importação de ranking não disponível no momento.", nil)
		return
	}

	isAdmin, err := checkGroupAdmin(ctx, h.bot, chatID, msg.From.ID, h.ownerID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to verify admin permission for /importranking", "chat_id", chatID, "user_id", msg.From.ID, "error", err)
		h.reply(ctx, chatID, "❌ Não foi possível confirmar sua permissão de administrador. Tente novamente.", nil)
		return
	}
	if !isAdmin {
		h.reply(ctx, chatID, "⚠️ Apenas administradores do grupo podem usar /importranking.", nil)
		return
	}

	cmdHint := importCommandHint(h.botUsername)
	payload := extractImportCommandPayload(msg.Text)
	fields := strings.Fields(payload)

	if len(fields) == 1 && strings.EqualFold(fields[0], "status") {
		h.handleImportStatus(ctx, chatID, cmdHint)
		return
	}
	if len(fields) >= 1 && strings.EqualFold(fields[0], "link") {
		h.handleImportLink(ctx, msg, fields[1:], cmdHint)
		return
	}

	raw := payload
	if raw == "" && msg.ReplyToMessage != nil {
		raw = strings.TrimSpace(msg.ReplyToMessage.Text)
		if raw == "" {
			raw = strings.TrimSpace(msg.ReplyToMessage.Caption)
		}
	}
	if raw == "" {
		h.reply(ctx, chatID, fmt.Sprintf(
			"📥 <b>Importar ranking</b>\n\n"+
				"• Responda à mensagem do ranking com <code>%s</code>, ou cole a lista abaixo do comando.\n"+
				"• Para ver pendências: <code>%s status</code>\n"+
				"• Para vincular um jogador manualmente, responda a uma mensagem dele com: <code>%s link &lt;linha&gt;</code>",
			html.EscapeString(cmdHint), html.EscapeString(cmdHint), html.EscapeString(cmdHint),
		), nil)
		return
	}

	if hasActiveGroupGame(ctx, h.service, game.ChatID(chatID)) {
		h.reply(ctx, chatID, "⚠️ Há uma partida em andamento neste grupo. Encerre-a antes de importar o ranking.", nil)
		return
	}

	now := time.Now().UTC()
	parsed, err := rankingimport.Parse(chatID, msg.From.ID, raw, now)
	if err != nil {
		h.reply(ctx, chatID, "⚠️ Não encontrei nenhuma linha válida no formato <code>Nome - Vitórias</code>.", nil)
		return
	}

	dbCtx, cancel := context.WithTimeout(ctx, importDBTimeout)
	defer cancel()

	staged, err := h.rankingImports.StageImport(dbCtx, parsed)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to stage ranking import", "chat_id", chatID, "error", err)
		h.reply(ctx, chatID, "❌ Não foi possível registrar a importação. Tente novamente.", nil)
		return
	}

	res, err := h.rankingImports.ApplyImport(dbCtx, rankingimport.ApplyRequest{
		ChatID:               chatID,
		ImportID:             staged.ID,
		ResetUpdatedToLegacy: false,
		Now:                  now,
	})
	if errors.Is(err, rankingimport.ErrConfirmationRequired) {
		text, markup := renderImportConfirmation(staged)
		h.reply(ctx, chatID, text, markup)
		return
	}
	if err != nil {
		h.logger.WarnContext(ctx, "failed to apply ranking import", "chat_id", chatID, "import_id", staged.ID, "error", err)
		h.reply(ctx, chatID, "❌ Não foi possível aplicar a importação. Tente novamente.", nil)
		return
	}

	text, markup := renderImportSummary(res, cmdHint)
	h.reply(ctx, chatID, text, markup)
}

func (h *CommandHandler) handleImportStatus(ctx context.Context, chatID int64, cmdHint string) {
	dbCtx, cancel := context.WithTimeout(ctx, importDBTimeout)
	defer cancel()

	imp, err := h.rankingImports.LatestImport(dbCtx, chatID)
	if errors.Is(err, rankingimport.ErrNotFound) {
		h.reply(ctx, chatID, fmt.Sprintf("ℹ️ Nenhuma importação registrada neste grupo ainda.\n\nUse <code>%s</code> respondendo à mensagem do ranking para começar.", html.EscapeString(cmdHint)), nil)
		return
	}
	if err != nil {
		h.logger.WarnContext(ctx, "failed to read latest import", "chat_id", chatID, "error", err)
		h.reply(ctx, chatID, "❌ Não foi possível consultar o status da importação.", nil)
		return
	}

	cfg, err := h.groupConfigs.GetOrCreateGroupConfig(dbCtx, chatID)
	if err == nil && cfg.RankingSystem == groups.Updated {
		text, markup := renderImportConfirmation(imp)
		h.reply(ctx, chatID, text, markup)
		return
	}

	res := rankingimport.Summarize(imp, nil, false, false)
	text, markup := renderImportSummary(res, cmdHint)
	h.reply(ctx, chatID, text, markup)
}

func (h *CommandHandler) handleImportLink(ctx context.Context, msg *telego.Message, args []string, cmdHint string) {
	chatID := msg.Chat.ID
	if len(args) != 1 {
		h.reply(ctx, chatID, fmt.Sprintf("⚠️ Uso correto: responda à mensagem do jogador com <code>%s link &lt;número_da_linha&gt;</code>.", html.EscapeString(cmdHint)), nil)
		return
	}
	line, err := strconv.Atoi(args[0])
	if err != nil || line <= 0 {
		h.reply(ctx, chatID, fmt.Sprintf("⚠️ Número de linha inválido. Ex.: <code>%s link 3</code>", html.EscapeString(cmdHint)), nil)
		return
	}
	if msg.ReplyToMessage == nil || msg.ReplyToMessage.From == nil || msg.ReplyToMessage.From.IsBot {
		h.reply(ctx, chatID, fmt.Sprintf("⚠️ Responda à mensagem do jogador que deseja vincular e envie <code>%s link %d</code>.", html.EscapeString(cmdHint), line), nil)
		return
	}

	target := msg.ReplyToMessage.From
	dbCtx, cancel := context.WithTimeout(ctx, importDBTimeout)
	defer cancel()

	imp, err := h.rankingImports.LatestImport(dbCtx, chatID)
	if errors.Is(err, rankingimport.ErrNotFound) {
		h.reply(ctx, chatID, "ℹ️ Nenhuma importação encontrada neste grupo para vincular.", nil)
		return
	}
	if err != nil {
		h.logger.WarnContext(ctx, "failed to load import for manual link", "chat_id", chatID, "error", err)
		h.reply(ctx, chatID, "❌ Não foi possível consultar a importação.", nil)
		return
	}

	now := time.Now().UTC()
	res, err := h.rankingImports.LinkEntry(dbCtx, chatID, imp.ID, line, groups.KnownUser{
		ChatID:      chatID,
		UserID:      target.ID,
		DisplayName: observedName(*target),
		Username:    target.Username,
		LastSeenAt:  now,
	}, now)
	if err != nil {
		switch {
		case errors.Is(err, rankingimport.ErrConfirmationRequired):
			text, markup := renderImportConfirmation(imp)
			h.reply(ctx, chatID, text, markup)
		case errors.Is(err, rankingimport.ErrEntryNotFound):
			h.reply(ctx, chatID, fmt.Sprintf("⚠️ A linha %d não existe na última importação.", line), nil)
		case errors.Is(err, rankingimport.ErrAlreadyApplied):
			h.reply(ctx, chatID, fmt.Sprintf("ℹ️ A linha %d já foi aplicada anteriormente.", line), nil)
		case errors.Is(err, rankingimport.ErrInvalid):
			h.reply(ctx, chatID, fmt.Sprintf("⚠️ A linha %d é inválida e não pode ser vinculada.", line), nil)
		default:
			h.logger.WarnContext(ctx, "failed to link import entry", "chat_id", chatID, "import_id", imp.ID, "line", line, "error", err)
			h.reply(ctx, chatID, "❌ Não foi possível vincular essa linha.", nil)
		}
		return
	}

	if h.observedCache != nil {
		h.observedCache.Mark(chatID, target.ID, observedName(*target), target.Username)
	}
	text, markup := renderImportSummary(res, cmdHint)
	h.reply(ctx, chatID, text, markup)
}

func (h *CallbackHandler) handleImportCallback(ctx context.Context, cq *telego.CallbackQuery, data string) {
	answer := func(text string, alert bool) {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            text,
			ShowAlert:       alert,
		})
	}
	if cq == nil || cq.Message == nil || cq.From.ID <= 0 {
		answer("⚠️ Requisição inválida.", true)
		return
	}
	if h.rankingImports == nil {
		answer("❌ Importação não disponível no momento.", true)
		return
	}
	chatID := cq.Message.GetChat().ID
	isAdmin, err := checkGroupAdmin(ctx, h.bot, chatID, cq.From.ID, h.ownerID)
	if err != nil {
		answer("❌ Não foi possível confirmar sua permissão de administrador.", true)
		return
	}
	if !isAdmin {
		answer("⚠️ Apenas administradores do grupo podem gerenciar importações.", true)
		return
	}

	var action, importID string
	switch {
	case strings.HasPrefix(data, "imp_confirm_"):
		action = "confirm"
		importID = strings.TrimPrefix(data, "imp_confirm_")
	case strings.HasPrefix(data, "imp_cancel_"):
		action = "cancel"
		importID = strings.TrimPrefix(data, "imp_cancel_")
	case strings.HasPrefix(data, "imp_resync_"):
		action = "resync"
		importID = strings.TrimPrefix(data, "imp_resync_")
	default:
		answer("⚠️ Ação inválida.", true)
		return
	}
	if importID == "" {
		answer("⚠️ Requisição inválida.", true)
		return
	}

	cmdHint := importCommandHint(h.botUsername)
	dbCtx, cancel := context.WithTimeout(ctx, importDBTimeout)
	defer cancel()

	switch action {
	case "cancel":
		err := h.rankingImports.DiscardStagedImport(dbCtx, chatID, importID)
		if errors.Is(err, rankingimport.ErrAlreadyApplied) {
			answer("ℹ️ Esta importação já teve pontos aplicados.", true)
			return
		}
		if err != nil && !errors.Is(err, rankingimport.ErrNotFound) {
			answer("❌ Não foi possível cancelar a importação.", true)
			return
		}
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   cq.Message.GetMessageID(),
			Text:        "🛑 <b>Importação cancelada.</b>\n\nO modo de ranking e os dados do grupo foram mantidos intactos.",
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}},
		})
		answer("Importação cancelada.", false)

	case "confirm":
		if hasActiveGroupGame(ctx, h.service, game.ChatID(chatID)) {
			answer("⚠️ Encerre a partida em andamento antes de converter o ranking.", true)
			return
		}
		res, err := h.rankingImports.ApplyImport(dbCtx, rankingimport.ApplyRequest{
			ChatID:               chatID,
			ImportID:             importID,
			ResetUpdatedToLegacy: true,
			Now:                  time.Now().UTC(),
		})
		if errors.Is(err, rankingimport.ErrNotFound) {
			answer("⚠️ Importação não encontrada ou expirada.", true)
			return
		}
		if err != nil {
			h.logger.WarnContext(ctx, "failed to confirm ranking import", "chat_id", chatID, "import_id", importID, "error", err)
			answer("❌ Não foi possível aplicar a importação.", true)
			return
		}
		text, markup := renderImportSummary(res, cmdHint)
		if markup == nil {
			markup = &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}}
		}
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   cq.Message.GetMessageID(),
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: markup,
		})
		answer("✅ Importação concluída!", false)

	case "resync":
		res, err := h.rankingImports.ReconcileImport(dbCtx, chatID, importID, time.Now().UTC())
		if errors.Is(err, rankingimport.ErrConfirmationRequired) {
			answer("⚠️ Confirme primeiro a conversão para Vitória.", true)
			return
		}
		if errors.Is(err, rankingimport.ErrNotFound) {
			answer("⚠️ Importação não encontrada.", true)
			return
		}
		if err != nil {
			h.logger.WarnContext(ctx, "failed to reconcile ranking import", "chat_id", chatID, "import_id", importID, "error", err)
			answer("❌ Não foi possível reconciliar os pendentes.", true)
			return
		}
		text, markup := renderImportSummary(res, cmdHint)
		if markup == nil {
			markup = &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}}
		}
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   cq.Message.GetMessageID(),
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: markup,
		})
		if len(res.NewlyApplied) == 0 && len(res.PendingEntries) > 0 {
			answer("Nenhum novo jogador reconhecido ainda.", false)
		} else {
			answer(fmt.Sprintf("✅ %d jogador(es) vinculado(s)!", len(res.NewlyApplied)), false)
		}
	}
}

func renderImportConfirmation(imp rankingimport.Import) (string, *telego.InlineKeyboardMarkup) {
	validCount := 0
	for _, e := range imp.Entries {
		if e.Status != rankingimport.Invalid {
			validCount++
		}
	}
	text := fmt.Sprintf(
		"⚠️ <b>Grupo em modo Colocação</b>\n\n"+
			"O ranking informado usa o sistema de <b>Vitória</b> (%d registro(s) detectado(s) para <b>%s</b>).\n\n"+
			"Para importar esses pontos:\n"+
			"• O sistema do grupo será alterado de <b>Colocação</b> para <b>Vitória</b>;\n"+
			"• <b>Todos os dados atuais de Colocação deste grupo</b> (pontuações e histórico de partidas do grupo) <b>serão excluídos</b>.\n\n"+
			"Deseja continuar?",
		validCount,
		html.EscapeString(ranking.MonthName(imp.MonthStart)),
	)
	markup := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{{
				Text:         "⚠️ Trocar para Vitória e apagar dados",
				Style:        telego.ButtonStyleDanger,
				CallbackData: "imp_confirm_" + imp.ID,
			}},
			{{
				Text:         "❌ Cancelar",
				CallbackData: "imp_cancel_" + imp.ID,
			}},
		},
	}
	return text, markup
}

func renderImportSummary(res rankingimport.ApplyResult, cmdHint string) (string, *telego.InlineKeyboardMarkup) {
	monthName := ranking.MonthName(res.Import.MonthStart)
	var b strings.Builder
	b.WriteString("📥 <b>Importação de ranking</b>")
	if monthName != "" {
		b.WriteString(" · " + html.EscapeString(monthName))
	}
	b.WriteString("\n\n")

	if res.GroupConverted {
		if res.DeletedExistingData {
			b.WriteString("♻️ Grupo convertido para <b>Vitória</b> e dados anteriores de <b>Colocação</b> removidos.\n\n")
		} else {
			b.WriteString("⚙️ Grupo convertido para <b>Vitória</b>.\n\n")
		}
	}

	if len(res.NewlyApplied) > 0 {
		fmt.Fprintf(&b, "✅ <b>Aplicados agora (%d):</b>\n", len(res.NewlyApplied))
		for _, e := range res.NewlyApplied {
			line := fmt.Sprintf("• %s · +%s", html.EscapeString(strings.TrimSpace(e.ImportedName)), ranking.FormatScore(groups.Legacy, e.Score))
			if messageUnits(b.String()+line+"\n") > rankingMessageLimit-400 {
				b.WriteString("• …\n")
				break
			}
			b.WriteString(line + "\n")
		}
		b.WriteByte('\n')
	}

	if res.AlreadyAppliedCount > 0 {
		fmt.Fprintf(&b, "ℹ️ <b>Já aplicados anteriormente:</b> %d\n\n", res.AlreadyAppliedCount)
	}

	if len(res.PendingEntries) > 0 {
		fmt.Fprintf(&b, "⏳ <b>Pendentes de vínculo (%d):</b>\n", len(res.PendingEntries))
		shownPending := 0
		for _, e := range res.PendingEntries {
			reason := "não encontrado"
			if e.Status == rankingimport.Ambiguous {
				reason = "nome ambíguo"
			}
			line := fmt.Sprintf("%d. %s (%s) — <i>%s</i>", e.Line, html.EscapeString(strings.TrimSpace(e.ImportedName)), ranking.FormatScore(groups.Legacy, e.Score), reason)
			if messageUnits(b.String()+line+"\n") > rankingMessageLimit-320 {
				fmt.Fprintf(&b, "… e mais %d pendente(s).\n", len(res.PendingEntries)-shownPending)
				break
			}
			b.WriteString(line + "\n")
			shownPending++
		}
		fmt.Fprintf(&b, "\n💡 Quando os jogadores interagirem no grupo, toque em <b>Reconciliar pendentes</b> ou responda à mensagem do jogador com:\n<code>%s link &lt;linha&gt;</code>", html.EscapeString(cmdHint))
	} else if len(res.NewlyApplied) == 0 && res.AlreadyAppliedCount > 0 {
		b.WriteString("✅ Todos os registros válidos desta importação já foram aplicados.")
	} else {
		b.WriteString("✅ Todos os registros válidos foram vinculados e somados ao ranking do mês.")
	}

	if len(res.InvalidEntries) > 0 {
		fmt.Fprintf(&b, "\n\n⚠️ %d linha(s) ignorada(s) por formato inválido.", len(res.InvalidEntries))
	}

	var markup *telego.InlineKeyboardMarkup
	if len(res.PendingEntries) > 0 {
		markup = &telego.InlineKeyboardMarkup{
			InlineKeyboard: [][]telego.InlineKeyboardButton{{
				{
					Text:         "🔄 Reconciliar pendentes",
					Style:        telego.ButtonStylePrimary,
					CallbackData: "imp_resync_" + res.Import.ID,
				},
			}},
		}
	}
	return b.String(), markup
}
