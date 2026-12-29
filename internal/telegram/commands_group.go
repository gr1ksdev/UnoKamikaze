package telegram

import (
	"context"
	"errors"
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
	"strings"
	"time"
)

// handleSwapGlobal is the owner-only /swap panel in private chat. Without
// OWNER_ID configured, or for anyone else, it stays silent: the command is
// not advertised in any menu and must not become an oracle.
func (h *CommandHandler) handleSwapGlobal(ctx context.Context, msg *telego.Message, fields []string) {
	if msg == nil || msg.From == nil || h.ownerID <= 0 || msg.From.ID != h.ownerID {
		return
	}
	if h.globalSettings == nil {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrGlobalConfigUnavailable), nil)
		return
	}
	if len(fields) > 1 {
		var target bool
		switch strings.ToLower(fields[1]) {
		case "on", "ligar", "ligada":
			target = true
		case "off", "desligar", "desligada":
			target = false
		default:
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.SwapUsage), nil)
			return
		}
		if _, err := h.globalSettings.SetGlobalSwapHands(ctx, target); err != nil {
			h.logger.WarnContext(ctx, "failed to set global swap hands", "error", err)
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrChangeGlobal), nil)
			return
		}
	}
	globalOn := globalSwapHands(ctx, h.globalSettings, h.logger)
	h.reply(ctx, msg.Chat.ID, RenderGlobalSwapConfig(langFrom(ctx), globalOn), makeGlobalSwapButtons(langFrom(ctx), globalOn))
}

// rulesForGroup freezes the hand-swap choice into the rules of a new game
// (normal or x1): explicit group choice wins, otherwise the global default,
// otherwise on. Running games are never touched.
func (h *CommandHandler) rulesForGroup(ctx context.Context, config groups.Config) uno.Rules {
	rules := uno.CaseiroRules()
	svc := groups.Service{Global: h.globalSettings}
	rules.AllowSwapHands = svc.EffectiveSwapHands(ctx, config)
	return rules
}

func (h *CommandHandler) handleConfig(ctx context.Context, msg *telego.Message) {
	if msg == nil || msg.From == nil {
		return
	}
	chatID := msg.Chat.ID
	actorID := msg.From.ID

	svc := h.getGroupsService()
	if svc == nil {
		h.reply(ctx, chatID, i18n.T(langFrom(ctx), i18n.ErrConfigUnavailable), nil)
		return
	}

	if svc.Repository != nil {
		if _, err := svc.Repository.GetOrCreateGroupConfig(ctx, chatID); err != nil {
			h.logger.WarnContext(ctx, "failed to ensure group config in /settings", "chat_id", chatID, "error", err)
		} else if h.knownUsers != nil {
			if err := h.knownUsers.ObserveGroupUser(ctx, groups.KnownUser{
				ChatID:      chatID,
				UserID:      actorID,
				DisplayName: observedName(*msg.From),
				Username:    msg.From.Username,
				LastSeenAt:  time.Now().UTC(),
			}); err != nil {
				h.logger.WarnContext(ctx, "failed to observe user in /settings", "chat_id", chatID, "error", err)
			}
		}
	}

	cfg, allowed, err := svc.CanConfigureUser(ctx, chatID, actorID)
	if err != nil && !errors.Is(err, groups.ErrForbidden) {
		h.logger.WarnContext(ctx, "failed to check config permissions", "chat_id", chatID, "user_id", actorID, "error", err)
	}

	if !allowed {
		h.reply(ctx, chatID, i18n.T(langFrom(ctx), i18n.OnlyAdminsConfig), nil)
		return
	}

	text := h.renderer.RenderGroupConfig(langFrom(ctx), cfg, globalSwapHands(ctx, h.globalSettings, h.logger))
	buttons := makeGroupConfigButtons(langFrom(ctx), cfg)
	h.reply(ctx, chatID, text, buttons)
}

func (h *CommandHandler) HandleMyChatMember(ctx context.Context, update *telego.ChatMemberUpdated) {
	if update == nil {
		return
	}
	chatID := update.Chat.ID
	isGroup := update.Chat.Type == "group" || update.Chat.Type == "supergroup"
	if !isGroup {
		return
	}

	if update.OldChatMember == nil || update.NewChatMember == nil {
		return
	}

	oldStatus := update.OldChatMember.MemberStatus()
	newStatus := update.NewChatMember.MemberStatus()

	wasAbsent := oldStatus == telego.MemberStatusLeft || oldStatus == telego.MemberStatusBanned
	isPresent := newStatus == telego.MemberStatusMember || newStatus == telego.MemberStatusAdministrator
	wasPresent := oldStatus == telego.MemberStatusMember || oldStatus == telego.MemberStatusAdministrator ||
		oldStatus == telego.MemberStatusCreator || oldStatus == telego.MemberStatusRestricted
	isAbsent := newStatus == telego.MemberStatusLeft || newStatus == telego.MemberStatusBanned

	// Bot removed (or banned) from the group: erase everything the group
	// owns. A mere demotion (administrator -> member) is neither absent
	// nor a join, so it falls through both branches and changes nothing.
	if wasPresent && isAbsent {
		h.handleBotRemoved(ctx, chatID)
		return
	}
	if !wasAbsent || !isPresent {
		return
	}

	svc := h.getGroupsService()
	if svc != nil {
		// Rejoining lifts the removal tombstone before any write below, so
		// the group starts being observed and configured again.
		svc.ClearGroupRemoval(ctx, chatID)
	}
	if update.Chat.Title != "" && svc != nil {
		_ = svc.ObserveGroupTitle(ctx, chatID, update.Chat.Title)
	}
	if update.From.ID > 0 && !update.From.IsBot {
		if svc != nil {
			if _, err := svc.RecordInstallation(ctx, chatID, update.From.ID); err != nil {
				h.logger.WarnContext(ctx, "failed to record bot installation", "chat_id", chatID, "user_id", update.From.ID, "error", err)
			}
		}
		if h.knownUsers != nil {
			if err := h.knownUsers.ObserveGroupUser(ctx, groups.KnownUser{
				ChatID:      chatID,
				UserID:      update.From.ID,
				DisplayName: observedName(update.From),
				Username:    update.From.Username,
				LastSeenAt:  time.Now().UTC(),
			}); err != nil {
				h.logger.WarnContext(ctx, "failed to observe installer user", "chat_id", chatID, "error", err)
			}
		}
	}

	config := groups.Defaults(chatID)
	if svc != nil && svc.Repository != nil {
		if c, err := svc.Repository.GetOrCreateGroupConfig(ctx, chatID); err == nil {
			config = c
		}
	}

	lang := h.languageFor(ctx, &update.From)
	text := h.renderer.RenderGroupWelcome(lang, config)
	buttons := makeGroupWelcomeButtons(lang, chatID)
	h.reply(ctx, chatID, text, buttons)
}

// handleX1New opens a head-to-head challenge. The creator is the first player;
// the second one joins by pressing the rich "Entrar" button in the group.
func (h *CommandHandler) handleBotRemoved(ctx context.Context, chatID int64) {
	if h.service != nil {
		if result, err := h.service.DiscardChat(ctx, game.ChatID(chatID)); err != nil {
			h.logger.WarnContext(ctx, "failed to discard game of removed group", "chat_id", chatID, "error", err)
		} else {
			if h.current != nil {
				h.current.forgetGames(result.GameIDs)
			}
			if result.RemovedActive || result.RemovedHistory > 0 {
				h.logger.InfoContext(ctx, "discarded game of removed group",
					"chat_id", chatID, "removed_active", result.RemovedActive, "removed_history", result.RemovedHistory)
			}
		}
	}
	h.ensuredChats.Delete(chatID)

	svc := h.getGroupsService()
	if svc == nil {
		return
	}
	counts, err := svc.DeleteGroupData(ctx, chatID)
	if err != nil {
		// One retry: a transient database failure should not leave the
		// group's data behind forever. The tombstone is already set, so
		// nothing recreates rows in between.
		counts, err = svc.DeleteGroupData(ctx, chatID)
	}
	if err != nil {
		h.logger.WarnContext(ctx, "failed to delete data of removed group", "chat_id", chatID, "error", err)
		return
	}
	h.logger.InfoContext(ctx, "deleted data of removed group",
		"chat_id", chatID,
		"configs", counts.Configs,
		"group_stats", counts.GroupStats,
		"monthly_stats", counts.MonthlyStats,
		"completed_games", counts.CompletedGames,
		"completed_game_players", counts.CompletedGamePlayers,
		"ranking_imports", counts.RankingImports,
		"ranking_import_entries", counts.RankingImportEntries,
		"x1_matches", counts.X1Matches,
		"known_group_users", counts.KnownGroupUsers)
}

// handleChatMigration moves a group's data and active game to the new chat
// id after a supergroup upgrade. Both service messages (old group and new
// supergroup) call this; the second one finds nothing left to move and is
// a no-op. Failures are logged, never propagated.
func (h *CommandHandler) handleChatMigration(ctx context.Context, oldChatID, newChatID int64) {
	if oldChatID == 0 || newChatID == 0 || oldChatID == newChatID {
		return
	}
	if h.service != nil {
		if h.service.MigrateChat(ctx, game.ChatID(oldChatID), game.ChatID(newChatID)) {
			h.logger.InfoContext(ctx, "moved active game to migrated chat",
				"old_chat_id", oldChatID, "new_chat_id", newChatID)
		}
	}
	if _, ok := h.ensuredChats.Load(oldChatID); ok {
		h.ensuredChats.Delete(oldChatID)
		h.ensuredChats.Store(newChatID, struct{}{})
	}
	svc := h.getGroupsService()
	if svc == nil {
		return
	}
	counts, err := svc.MigrateGroupData(ctx, oldChatID, newChatID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to migrate group data",
			"old_chat_id", oldChatID, "new_chat_id", newChatID, "error", err)
		return
	}
	if counts.Configs > 0 || counts.GroupStats > 0 || counts.CompletedGames > 0 {
		h.logger.InfoContext(ctx, "migrated group data to supergroup",
			"old_chat_id", oldChatID, "new_chat_id", newChatID,
			"configs", counts.Configs,
			"group_stats", counts.GroupStats,
			"monthly_stats", counts.MonthlyStats,
			"completed_games", counts.CompletedGames,
			"ranking_imports", counts.RankingImports,
			"x1_matches", counts.X1Matches,
			"known_group_users", counts.KnownGroupUsers)
	}
}
