// Package i18n holds the bot's user-facing texts for the entry surfaces
// (/start, help, command menus, language picker) in English, Portuguese,
// Spanish and Russian. Portuguese is the source language; English is the
// default whenever a user's language cannot be detected or is unsupported.
//
// Game messages (lobby, narrator, errors) are not translated yet and stay
// Portuguese until the next phase; new keys land here with all four
// translations at once, enforced by TestCatalogComplete.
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

	StatsLoading      Key = "stats_loading"
	StatsUnavailable  Key = "stats_unavailable"
	StatsError        Key = "stats_error"
	StatsGlobalTitle  Key = "stats_global_title"
	StatsInGroup      Key = "stats_in_group" // %s = group title
	StatsEmptyHere    Key = "stats_empty_here"
	StatsEmptyGlobal  Key = "stats_empty_global"
	StatsGames        Key = "stats_games"
	StatsWins         Key = "stats_wins"
	StatsPoints       Key = "stats_points"
	StatsBest         Key = "stats_best" // %d = position
	StatsAvg          Key = "stats_avg"  // %s = average
	StatsRankPos      Key = "stats_rank_pos"
	StatsGlobalFooter Key = "stats_global_footer"
	StatsGlobalNoRank Key = "stats_global_no_rank"

	GroupOnlyWarning Key = "group_only_warning" // %s = /help

	DescStartPrivate   Key = "desc_start_private"
	DescRankingPrivate Key = "desc_ranking_private"
	DescStatsPrivate   Key = "desc_stats_private"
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
	DescStats          Key = "desc_stats"
	DescSettings       Key = "desc_settings"
	DescImport         Key = "desc_importranking"
	DescReset          Key = "desc_reset"
	DescHelp           Key = "desc_help"
	DescX1New          Key = "desc_x1new"
	DescX1Hist         Key = "desc_x1history"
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
	StatsLoading, StatsUnavailable, StatsError, StatsGlobalTitle, StatsInGroup,
	StatsEmptyHere, StatsEmptyGlobal, StatsGames, StatsWins, StatsPoints,
	StatsBest, StatsAvg, StatsRankPos, StatsGlobalFooter, StatsGlobalNoRank,
	GroupOnlyWarning,
	DescStartPrivate, DescRankingPrivate, DescStatsPrivate,
	DescNew, DescJoin, DescStart, DescLeave, DescClose, DescOpen, DescKill,
	DescSkip, DescKick, DescState, DescRanking, DescStats, DescSettings,
	DescImport, DescReset, DescHelp, DescX1New, DescX1Hist,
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
