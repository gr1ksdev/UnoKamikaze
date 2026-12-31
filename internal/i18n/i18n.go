// Package i18n holds every user-facing text of the bot — entry surfaces
// (/start, help, command menus, language picker) and game messages
// (lobby, narrator, errors, inline hand, settings, duels) — in English,
// Portuguese, Spanish and Russian. Portuguese is the source language;
// English is the default whenever a user's language cannot be detected
// or is unsupported. New keys land here with all four translations at
// once, enforced by TestCatalogComplete. The ranking-import tool is the
// one exception: it stays Portuguese (admin-only, see import_ranking.go).
package i18n

import (
	"fmt"
	"strings"
)

// Lang is a supported bot language.
type Lang string

const (
	EN Lang = "en"
	PT Lang = "pt"
	ES Lang = "es"
	RU Lang = "ru"
)

// Default is used when detection fails or the language is unsupported.
const Default = EN

// All lists every supported language, default first.
var All = []Lang{EN, PT, ES, RU}

// Flag is the picker flag for the language.
func (l Lang) Flag() string {
	switch l {
	case PT:
		return "🇧🇷"
	case ES:
		return "🇪🇸"
	case RU:
		return "🇷🇺"
	default:
		return "🇬🇧"
	}
}

// NativeName is the language name in the language itself, for the picker.
func (l Lang) NativeName() string {
	switch l {
	case PT:
		return "Português"
	case ES:
		return "Español"
	case RU:
		return "Русский"
	default:
		return "English"
	}
}

// Parse validates a stored language code.
func Parse(code string) (Lang, bool) {
	switch Lang(strings.ToLower(strings.TrimSpace(code))) {
	case EN, PT, ES, RU:
		return Lang(strings.ToLower(strings.TrimSpace(code))), true
	}
	return Default, false
}

// Detect maps a Telegram language_code (IETF tag such as "pt-br") to a
// supported language, falling back to English for anything else.
func Detect(languageCode string) Lang {
	code := strings.ToLower(strings.TrimSpace(languageCode))
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	if lang, ok := Parse(code); ok {
		return lang
	}
	return Default
}

// Key identifies one catalog text.
type Key string

const (
	WelcomeTitle Key = "welcome_title"
	WelcomeBody  Key = "welcome_body"
	WelcomeSteps Key = "welcome_steps"

	BtnAddGroup  Key = "btn_add_group"
	BtnHowToPlay Key = "btn_how_to_play"
	BtnCommands  Key = "btn_commands"
	BtnLanguage  Key = "btn_language"

	HowToTitle Key = "howto_title"
	HowToIntro Key = "howto_intro"
	HowToHand  Key = "howto_hand" // %s = @bot mention

	RulesTitle   Key = "rules_title"
	RuleGoal     Key = "rule_goal"
	RuleCards    Key = "rule_cards"
	RuleDraw     Key = "rule_draw"
	RuleEffects  Key = "rule_effects"
	RuleStacking Key = "rule_stacking"
	RuleBluff    Key = "rule_bluff"
	RuleSwap     Key = "rule_swap"
	RuleUno      Key = "rule_uno"
	RuleTime     Key = "rule_time"
	RuleLimits   Key = "rule_limits"
	RuleRanking  Key = "rule_ranking"

	CommandsTitle       Key = "commands_title"
	CommandsGroupHint   Key = "commands_group_hint" // %s = example command
	CommandsPrivateHint Key = "commands_private_hint"
	HelpFooter          Key = "help_footer"
	HelpTitle           Key = "help_title"
	HelpIntro           Key = "help_intro"

	LanguageTitle   Key = "language_title"
	LanguagePrompt  Key = "language_prompt"
	LanguageChanged Key = "language_changed"

	BtnBack Key = "btn_back"

	HowToSpecialTitle Key = "howto_special_title"
	HowToHouseTitle   Key = "howto_house_title"
	HowToRankingTitle Key = "howto_ranking_title"

	CommandsGroupTitle   Key = "commands_group_title"
	CommandsPrivateTitle Key = "commands_private_title"

	RankingMonthTitle    Key = "ranking_month_title" // %s = month name
	RankingGroupTitle    Key = "ranking_group_title"
	RankingYourTitle     Key = "ranking_your_title"
	RankingPlayerCol     Key = "ranking_player_col"
	RankingGroupCol      Key = "ranking_group_col"
	RankingPointsCol     Key = "ranking_points_col"
	RankingPtsCol        Key = "ranking_pts_col"
	RankingTotal         Key = "ranking_total"
	RankingPlacement     Key = "ranking_placement"
	RankingVictory       Key = "ranking_victory"
	RankingEmptyMonth    Key = "ranking_empty_month"
	RankingEmptyPrivate  Key = "ranking_empty_private"
	RankingMorePlayers   Key = "ranking_more_players" // %d = count
	RankingMorePlayer    Key = "ranking_more_player"
	RankingMoreGroups    Key = "ranking_more_groups" // %d = count
	RankingMoreGroup     Key = "ranking_more_group"
	RankingErrorGroup    Key = "ranking_error_group"
	RankingErrorPrivate  Key = "ranking_error_private"
	RankingGroupFallback Key = "ranking_group_fallback" // %d = chat id

	MyStatsTitle           Key = "my_stats_title"
	CardPointsMonth        Key = "card_points_month"
	CardGames              Key = "card_games"
	CardWins               Key = "card_wins"
	CardPointsPerGame      Key = "card_points_per_game"
	CardAvgPosition        Key = "card_avg_position"
	CardCurrentStreak      Key = "card_current_streak"
	CardBestStreak         Key = "card_best_streak"
	CardNotLast            Key = "card_not_last"
	CardLastPlace          Key = "card_last_place"
	RankingDeleteOnlyOwner Key = "ranking_delete_only_owner"
	CardAllGroups          Key = "card_all_groups"
	CardPlace              Key = "card_place" // %s = ordinal, e.g. 2º
	CardBadge              Key = "card_badge" // %s = ranking system name

	GroupOnlyWarning Key = "group_only_warning" // %s = /help

	DescStartPrivate   Key = "desc_start_private"
	DescRankingPrivate Key = "desc_ranking_private"
	DescNew            Key = "desc_newgame"
	DescJoin           Key = "desc_join"
	DescStart          Key = "desc_start"
	DescLeave          Key = "desc_leave"
	DescClose          Key = "desc_close"
	DescOpen           Key = "desc_open"
	DescKill           Key = "desc_kill"
	DescSkip           Key = "desc_skip"
	DescKick           Key = "desc_kick"
	DescState          Key = "desc_state"
	DescRanking        Key = "desc_ranking"
	DescSettings       Key = "desc_settings"
	DescImport         Key = "desc_importranking"
	DescReset          Key = "desc_reset"
	DescHelp           Key = "desc_help"
	DescX1New          Key = "desc_x1new"
	DescX1Hist         Key = "desc_x1history"

	BtnStartGame               Key = "btn_start_game"
	BtnYourCards               Key = "btn_your_cards"
	BtnConfigure               Key = "btn_configure"
	BtnSwapInherit             Key = "btn_swap_inherit"
	BtnSwapOn                  Key = "btn_swap_on"
	BtnSwapOff                 Key = "btn_swap_off"
	BtnGlobalSwapOn            Key = "btn_global_swap_on"
	BtnGlobalSwapOff           Key = "btn_global_swap_off"
	StateOn                    Key = "state_on"
	StateOff                   Key = "state_off"
	RankingVictoryName         Key = "ranking_victory_name"
	RankingPlacementName       Key = "ranking_placement_name"
	RankingByVictory           Key = "ranking_by_victory"
	RankingByPlacement         Key = "ranking_by_placement"
	PlayerFallback             Key = "player_fallback"
	CardOne                    Key = "card_one"
	CardFew                    Key = "card_few"
	CardMany                   Key = "card_many"
	ColorRed                   Key = "color_red"
	ColorBlue                  Key = "color_blue"
	ColorGreen                 Key = "color_green"
	ColorYellow                Key = "color_yellow"
	ColorNone                  Key = "color_none"
	RankDrawTwo                Key = "rank_draw_two"
	RankReverse                Key = "rank_reverse"
	RankSkip                   Key = "rank_skip"
	RankSwap                   Key = "rank_swap"
	RankWild                   Key = "rank_wild"
	RankWildDrawFour           Key = "rank_wild_draw_four"
	LobbyLockedStart           Key = "lobby_locked_start"
	LobbyLockedNeedTwo         Key = "lobby_locked_need_two"
	LobbyOpen                  Key = "lobby_open"
	LobbyOpenNeedTwo           Key = "lobby_open_need_two"
	GameEnded                  Key = "game_ended"
	ClosedCancelled            Key = "closed_cancelled"
	ClosedDeparture            Key = "closed_departure"
	TopCard                    Key = "top_card"
	ActiveColorLine            Key = "active_color"
	DrawAccumulated            Key = "draw_accumulated"
	PlacementsLabel            Key = "placements_label"
	PlacementsTitle            Key = "placements_title"
	WaitingSwapChoose          Key = "waiting_swap_choose"
	WaitingColorChoose         Key = "waiting_color_choose"
	WaitingSwapBlock           Key = "waiting_swap_block"
	TurnOf                     Key = "turn_of"
	StillTurnOf                Key = "still_turn_of"
	ChooseColorPrompt          Key = "choose_color_prompt"
	ChooseSwapPrompt           Key = "choose_swap_prompt"
	SwapBlockPrompt            Key = "swap_block_prompt"
	SkipNotice                 Key = "skip_notice"
	BluffCaught                Key = "bluff_caught"
	BluffNotCaught             Key = "bluff_not_caught"
	HandPassed                 Key = "hand_passed"
	SwapBlockedMsg             Key = "swap_blocked"
	LostTurnBlock              Key = "lost_turn_block"
	UnoAnnouncement            Key = "uno_announcement"
	GameStartedTitle           Key = "game_started_title"
	GameStartedToast           Key = "game_started_toast"
	StateUpdated               Key = "state_updated"
	JoinedGame                 Key = "joined_game"
	LeftGame                   Key = "left_game"
	KickedPlayer               Key = "kicked_player"
	CancelledByAdmin           Key = "cancelled_by_admin"
	CancelledByOwner           Key = "cancelled_by_owner"
	RoomUnlocked               Key = "room_unlocked"
	RoomLocked                 Key = "room_locked"
	RoomAlreadyOpen            Key = "room_already_open"
	RoomAlreadyLocked          Key = "room_already_locked"
	PointsTitle                Key = "points_title"
	PointsDeparture            Key = "points_departure"
	PointsOutOfRanking         Key = "points_out_of_ranking"
	ErrInvalidRequest          Key = "err_invalid_request"
	ErrGameNotFound            Key = "err_game_not_found"
	ErrGameAlreadyStarted      Key = "err_game_already_started"
	OnlyJoinedCanStart         Key = "only_joined_can_start"
	NeedTwoPlayers             Key = "need_two_players"
	ErrStartGame               Key = "err_start_game"
	GameChanged                Key = "game_changed"
	ErrIdentifiableUser        Key = "err_identifiable_user"
	ErrForumTopic              Key = "err_forum_topic"
	ErrForumTopicReset         Key = "err_forum_topic_reset"
	ResetIdentifiable          Key = "reset_identifiable"
	GroupOnlyShort             Key = "group_only_short"
	ResetAdminCheckFailed      Key = "reset_admin_check_failed"
	ResetOnlyOwnerAdmin        Key = "reset_only_owner_admin"
	ResetAuthChanged           Key = "reset_auth_changed"
	ResetFailed                Key = "reset_failed"
	ResetQueueRenewed          Key = "reset_queue_renewed"
	ResetDone                  Key = "reset_done"
	ErrGameInProgress          Key = "err_game_in_progress"
	ErrCreateGame              Key = "err_create_game"
	ErrNoOpenGame              Key = "err_no_open_game"
	ErrFetchGame               Key = "err_fetch_game"
	ErrAlreadyFinishedJoin     Key = "err_already_finished_join"
	ErrAlreadyJoined           Key = "err_already_joined"
	ErrRoomLockedJoin          Key = "err_room_locked_join"
	ErrPlayerLimit             Key = "err_player_limit"
	ErrGameFinished            Key = "err_game_finished"
	ErrLateJoin                Key = "err_late_join"
	ErrJoinGame                Key = "err_join_game"
	ErrNoActiveGame            Key = "err_no_active_game"
	CancelAdminCheckFailed     Key = "cancel_admin_check_failed"
	CancelOnlyOwnerAdmin       Key = "cancel_only_owner_admin"
	ErrCancelGame              Key = "err_cancel_game"
	ErrNotInGame               Key = "err_not_in_game"
	ErrLeaveGame               Key = "err_leave_game"
	ErrNoGameRecent            Key = "err_no_game_recent"
	ErrGameState               Key = "err_game_state"
	ErrConsultGame             Key = "err_consult_game"
	LockOnlyOwner              Key = "lock_only_owner"
	ErrChangeEntries           Key = "err_change_entries"
	SkipWait                   Key = "skip_wait"
	SkipOnlyPlayers            Key = "skip_only_players"
	ErrSkipTurn                Key = "err_skip_turn"
	KickReplyHint              Key = "kick_reply_hint"
	KickUseLeave               Key = "kick_use_leave"
	KickOnlyOwnerAdmin         Key = "kick_only_owner_admin"
	KickNotInGame              Key = "kick_not_in_game"
	ErrKickPlayer              Key = "err_kick_player"
	BotAdded                   Key = "bot_added"
	SettingsTitle              Key = "settings_title"
	SettingsFooter             Key = "settings_footer"
	RankingPlacementTitle      Key = "ranking_placement_title"
	RankingPlacementDesc       Key = "ranking_placement_desc"
	RankingVictoryTitle        Key = "ranking_victory_title"
	RankingVictoryDesc         Key = "ranking_victory_desc"
	SwapOnTitle                Key = "swap_on_title"
	SwapOnDesc                 Key = "swap_on_desc"
	SwapOffTitle               Key = "swap_off_title"
	SwapOffDesc                Key = "swap_off_desc"
	SwapInheritTitle           Key = "swap_inherit_title"
	SwapInheritDesc            Key = "swap_inherit_desc"
	GlobalSwapTitle            Key = "global_swap_title"
	GlobalSwapBody             Key = "global_swap_body"
	SwapUsage                  Key = "swap_usage"
	ErrConfigUnavailable       Key = "err_config_unavailable"
	ErrGlobalConfigUnavailable Key = "err_global_config_unavailable"
	OnlyAdminsConfig           Key = "only_admins_config"
	ErrChangeConfig            Key = "err_change_config"
	ErrChangeGlobal            Key = "err_change_global"
	OnlyOwnerGlobal            Key = "only_owner_global"
	RankingSystemInvalid       Key = "ranking_system_invalid"
	RankingSwitchConfirm       Key = "ranking_switch_confirm"
	BtnConfirmRankingSwitch    Key = "btn_confirm_ranking_switch"
	BtnCancelRankingSwitch     Key = "btn_cancel_ranking_switch"
	RankingSwitchCancelled     Key = "ranking_switch_cancelled"
	RankingSystemChanged       Key = "ranking_system_changed"
	SwapOptionInvalid          Key = "swap_option_invalid"
	SwapNextGames              Key = "swap_next_games"
	SwapGlobalToast            Key = "swap_global_toast"
	GroupWelcomeTitle          Key = "group_welcome_title"
	GroupWelcomeBody           Key = "group_welcome_body"
	InlineNoGameTitle          Key = "inline_no_game_title"
	InlineNoGameDesc           Key = "inline_no_game_desc"
	InlineNoGameText           Key = "inline_no_game_text"
	InlineTapToPlay            Key = "inline_tap_to_play"
	InlineCardUnavailable      Key = "inline_card_unavailable"
	InlineGameState            Key = "inline_game_state"
	InlinePlayCard             Key = "inline_play_card"
	InlineClosedTitle          Key = "inline_closed_title"
	InlineClosedDesc           Key = "inline_closed_desc"
	InlineUnavailableTitle     Key = "inline_unavailable_title"
	InlineUnavailableDesc      Key = "inline_unavailable_desc"
	InlineUnavailableText      Key = "inline_unavailable_text"
	InlineLobbyTitle           Key = "inline_lobby_title"
	InlineLobbyDesc            Key = "inline_lobby_desc"
	InlineLobbyText            Key = "inline_lobby_text"
	InlineChooseColorTitle     Key = "inline_choose_color_title"
	InlineCardsTitle           Key = "inline_cards_title"
	InlineYourCardsTitle       Key = "inline_your_cards_title"
	InlineWaitingColorTitle    Key = "inline_waiting_color_title"
	InlineWaitingColorDesc     Key = "inline_waiting_color_desc"
	InlineDrawing              Key = "inline_drawing"
	InlineChallengeBluff       Key = "inline_challenge_bluff"
	InlinePass                 Key = "inline_pass"
	ErrGameUnavailable         Key = "err_game_unavailable"
	ErrGameClosedMsg           Key = "err_game_closed"
	StaleSelection             Key = "stale_selection"
	InlineKeepHandTitle        Key = "inline_keep_hand_title"
	InlineKeepHandDesc         Key = "inline_keep_hand_desc"
	InlineKeepHandText         Key = "inline_keep_hand_text"
	InlineSwapWithTitle        Key = "inline_swap_with_title"
	InlineSwapWithText         Key = "inline_swap_with_text"
	InlineWaitingPlayerTitle   Key = "inline_waiting_player_title"
	InlineWaitingPlayerDesc    Key = "inline_waiting_player_desc"
	InlineWaitingSwapTitle     Key = "inline_waiting_swap_title"
	InlineWaitingSwapDesc      Key = "inline_waiting_swap_desc"
	InlinePassHandText         Key = "inline_pass_hand_text"
	X1Title                    Key = "x1_title"
	X1WaitingPlayers           Key = "x1_waiting_players"
	X1WaitingOpponent          Key = "x1_waiting_opponent"
	BtnX1Join                  Key = "btn_x1_join"
	BtnX1Play                  Key = "btn_x1_play"
	X1Expired                  Key = "x1_expired"
	X1Started                  Key = "x1_started"
	X1EndTitle                 Key = "x1_end_title"
	X1EndTitleRich             Key = "x1_end_title_rich"
	X1MatchCol                 Key = "x1_match_col"
	X1ScoreCol                 Key = "x1_score_col"
	X1HistoryTitle             Key = "x1_history_title"
	X1HistoryTitleRich         Key = "x1_history_title_rich"
	X1HistoryEmpty             Key = "x1_history_empty"
	X1HistoryFooter            Key = "x1_history_footer"
	ErrX1Check                 Key = "err_x1_check"
	ErrAlreadyInGameDuel       Key = "err_already_in_game_duel"
	ErrGameOpenGroup           Key = "err_game_open_group"
	ErrOpenDuel                Key = "err_open_duel"
	X1HistoryUnavailable       Key = "x1_history_unavailable"
	ErrX1History               Key = "err_x1_history"
	ErrDuelNotFound            Key = "err_duel_not_found"
	ErrDuelStarted             Key = "err_duel_started"
	ErrDuelFull                Key = "err_duel_full"
	ErrAlreadyInGameJoinDuel   Key = "err_already_in_game_join_duel"
	ErrJoinDuel                Key = "err_join_duel"
	JoinedDuel                 Key = "joined_duel"
	ErrDuelNeedTwo             Key = "err_duel_need_two"
	ErrStartDuel               Key = "err_start_duel"
	DuelStartedToast           Key = "duel_started_toast"
)

// Keys lists every catalog key; the completeness test walks it.
var Keys = []Key{
	WelcomeTitle, WelcomeBody, WelcomeSteps,
	BtnAddGroup, BtnHowToPlay, BtnCommands, BtnLanguage,
	HowToTitle, HowToIntro, HowToHand,
	RulesTitle, RuleGoal, RuleCards, RuleDraw, RuleEffects, RuleStacking,
	RuleBluff, RuleSwap, RuleUno, RuleTime, RuleLimits, RuleRanking,
	CommandsTitle, CommandsGroupHint, CommandsPrivateHint, HelpFooter, HelpTitle, HelpIntro,
	LanguageTitle, LanguagePrompt, LanguageChanged,
	BtnBack, HowToSpecialTitle, HowToHouseTitle, HowToRankingTitle,
	CommandsGroupTitle, CommandsPrivateTitle,
	RankingMonthTitle, RankingGroupTitle, RankingYourTitle,
	RankingPlayerCol, RankingGroupCol, RankingPointsCol, RankingPtsCol,
	RankingTotal, RankingPlacement, RankingVictory,
	RankingEmptyMonth, RankingEmptyPrivate,
	RankingMorePlayers, RankingMorePlayer, RankingMoreGroups, RankingMoreGroup,
	RankingErrorGroup, RankingErrorPrivate, RankingGroupFallback,
	MyStatsTitle, CardPointsMonth, CardGames, CardWins, CardPointsPerGame,
	CardAvgPosition, CardCurrentStreak, CardBestStreak, CardNotLast,
	CardLastPlace, RankingDeleteOnlyOwner, CardAllGroups, CardPlace, CardBadge,
	GroupOnlyWarning,
	DescStartPrivate, DescRankingPrivate,
	DescNew, DescJoin, DescStart, DescLeave, DescClose, DescOpen, DescKill,
	DescSkip, DescKick, DescState, DescRanking, DescSettings,
	DescImport, DescReset, DescHelp, DescX1New, DescX1Hist,
	BtnStartGame, BtnYourCards, BtnConfigure, BtnSwapInherit, BtnSwapOn, BtnSwapOff,
	BtnGlobalSwapOn, BtnGlobalSwapOff, StateOn, StateOff, RankingVictoryName, RankingPlacementName,
	RankingByVictory, RankingByPlacement, PlayerFallback, CardOne, CardFew, CardMany,
	ColorRed, ColorBlue, ColorGreen, ColorYellow, ColorNone, RankDrawTwo,
	RankReverse, RankSkip, RankSwap, RankWild, RankWildDrawFour, LobbyLockedStart,
	LobbyLockedNeedTwo, LobbyOpen, LobbyOpenNeedTwo, GameEnded, ClosedCancelled, ClosedDeparture,
	TopCard, ActiveColorLine, DrawAccumulated, PlacementsLabel, PlacementsTitle, WaitingSwapChoose,
	WaitingColorChoose, WaitingSwapBlock, TurnOf, StillTurnOf, ChooseColorPrompt, ChooseSwapPrompt, SwapBlockPrompt,
	SkipNotice, BluffCaught, BluffNotCaught, HandPassed, SwapBlockedMsg, LostTurnBlock,
	UnoAnnouncement, GameStartedTitle, GameStartedToast, StateUpdated, JoinedGame, LeftGame,
	KickedPlayer, CancelledByAdmin, CancelledByOwner, RoomUnlocked, RoomLocked, RoomAlreadyOpen,
	RoomAlreadyLocked, PointsTitle, PointsDeparture, PointsOutOfRanking, ErrInvalidRequest, ErrGameNotFound,
	ErrGameAlreadyStarted, OnlyJoinedCanStart, NeedTwoPlayers, ErrStartGame, GameChanged, ErrIdentifiableUser,
	ErrForumTopic, ErrForumTopicReset, ResetIdentifiable, GroupOnlyShort, ResetAdminCheckFailed, ResetOnlyOwnerAdmin,
	ResetAuthChanged, ResetFailed, ResetQueueRenewed, ResetDone, ErrGameInProgress, ErrCreateGame,
	ErrNoOpenGame, ErrFetchGame, ErrAlreadyFinishedJoin, ErrAlreadyJoined, ErrRoomLockedJoin, ErrPlayerLimit,
	ErrGameFinished, ErrLateJoin, ErrJoinGame, ErrNoActiveGame, CancelAdminCheckFailed, CancelOnlyOwnerAdmin,
	ErrCancelGame, ErrNotInGame, ErrLeaveGame, ErrNoGameRecent, ErrGameState, ErrConsultGame,
	LockOnlyOwner, ErrChangeEntries, SkipWait, SkipOnlyPlayers, ErrSkipTurn, KickReplyHint,
	KickUseLeave, KickOnlyOwnerAdmin, KickNotInGame, ErrKickPlayer, BotAdded, SettingsTitle,
	SettingsFooter, RankingPlacementTitle, RankingPlacementDesc, RankingVictoryTitle, RankingVictoryDesc, SwapOnTitle,
	SwapOnDesc, SwapOffTitle, SwapOffDesc, SwapInheritTitle, SwapInheritDesc, GlobalSwapTitle,
	GlobalSwapBody, SwapUsage, ErrConfigUnavailable, ErrGlobalConfigUnavailable, OnlyAdminsConfig, ErrChangeConfig,
	ErrChangeGlobal, OnlyOwnerGlobal, RankingSystemInvalid, RankingSwitchConfirm, BtnConfirmRankingSwitch, BtnCancelRankingSwitch, RankingSwitchCancelled, RankingSystemChanged, SwapOptionInvalid,
	SwapNextGames, SwapGlobalToast, GroupWelcomeTitle, GroupWelcomeBody, InlineNoGameTitle, InlineNoGameDesc,
	InlineNoGameText, InlineTapToPlay, InlineCardUnavailable, InlineGameState, InlinePlayCard, InlineClosedTitle,
	InlineClosedDesc, InlineUnavailableTitle, InlineUnavailableDesc, InlineUnavailableText, InlineLobbyTitle, InlineLobbyDesc,
	InlineLobbyText, InlineChooseColorTitle, InlineCardsTitle, InlineYourCardsTitle, InlineWaitingColorTitle, InlineWaitingColorDesc,
	InlineDrawing, InlineChallengeBluff, InlinePass, ErrGameUnavailable, ErrGameClosedMsg, StaleSelection,
	InlineKeepHandTitle, InlineKeepHandDesc, InlineKeepHandText, InlineSwapWithTitle, InlineSwapWithText, InlineWaitingPlayerTitle,
	InlineWaitingPlayerDesc, InlineWaitingSwapTitle, InlineWaitingSwapDesc, InlinePassHandText, X1Title, X1WaitingPlayers,
	X1WaitingOpponent, BtnX1Join, BtnX1Play, X1Expired, X1Started, X1EndTitle,
	X1EndTitleRich, X1MatchCol, X1ScoreCol, X1HistoryTitle, X1HistoryTitleRich, X1HistoryEmpty,
	X1HistoryFooter, ErrX1Check, ErrAlreadyInGameDuel, ErrGameOpenGroup, ErrOpenDuel, X1HistoryUnavailable,
	ErrX1History, ErrDuelNotFound, ErrDuelStarted, ErrDuelFull, ErrAlreadyInGameJoinDuel, ErrJoinDuel,
	JoinedDuel, ErrDuelNeedTwo, ErrStartDuel, DuelStartedToast,
}
var catalogs = map[Lang]map[Key]string{
	EN: catalogEN,
	PT: catalogPT,
	ES: catalogES,
	RU: catalogRU,
}

// T returns the text for lang, falling back to English and never to an
// empty string. Args fill %s placeholders when present.
func T(lang Lang, key Key, args ...any) string {
	text := catalogs[lang][key]
	if text == "" {
		text = catalogs[Default][key]
	}
	if text == "" {
		return string(key)
	}
	if len(args) > 0 {
		return fmt.Sprintf(text, args...)
	}
	return text
}

// CardWord is the pluralized word for "card" next to a count: 1 carta,
// 2 cartas; Russian needs three forms (1 карта, 2 карты, 5 карт).
func CardWord(lang Lang, n int) string {
	if n == 1 {
		return T(lang, CardOne)
	}
	if lang == RU {
		if n%10 == 1 && n%100 != 11 {
			return T(lang, CardOne)
		}
		if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
			return T(lang, CardFew)
		}
		return T(lang, CardMany)
	}
	return T(lang, CardMany)
}

var monthNames = map[Lang][13]string{
	EN: {"", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	PT: {"", "Janeiro", "Fevereiro", "Março", "Abril", "Maio", "Junho", "Julho", "Agosto", "Setembro", "Outubro", "Novembro", "Dezembro"},
	ES: {"", "Enero", "Febrero", "Marzo", "Abril", "Mayo", "Junio", "Julio", "Agosto", "Septiembre", "Octubre", "Noviembre", "Diciembre"},
	RU: {"", "январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"},
}

// MonthName returns the month name (1-12) in lang, English on fallback.
func MonthName(lang Lang, month int) string {
	if month < 1 || month > 12 {
		return ""
	}
	if names, ok := monthNames[lang]; ok {
		return names[month]
	}
	return monthNames[Default][month]
}
