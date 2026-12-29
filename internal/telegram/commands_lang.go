package telegram

import (
	"strings"

	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/mymmrac/telego"
)

// commandID is a transport-independent name for an action. Every group and
// private chat accepts the same English spelling; entry texts follow the
// user's language (see internal/i18n), game texts stay Portuguese for now.
type commandID string

const (
	cmdNew           commandID = "newgame"
	cmdJoin          commandID = "join"
	cmdStart         commandID = "start"
	cmdLeave         commandID = "leave"
	cmdClose         commandID = "close"
	cmdOpen          commandID = "open"
	cmdKill          commandID = "kill"
	cmdSkip          commandID = "skip"
	cmdKick          commandID = "kick"
	cmdState         commandID = "state"
	cmdRanking       commandID = "ranking"
	cmdStats         commandID = "stats"
	cmdConfig        commandID = "settings"
	cmdImportRanking commandID = "importranking"
	cmdReset         commandID = "reset"
	cmdHelp          commandID = "help"
	cmdX1New         commandID = "x1new"
	cmdX1Hist        commandID = "x1history"
	// cmdSwap is owner-only and private-only; it stays out of every menu.
	cmdSwap commandID = "swap"
)

var commandNames = map[string]commandID{
	"newgame":       cmdNew,
	"join":          cmdJoin,
	"start":         cmdStart,
	"leave":         cmdLeave,
	"close":         cmdClose,
	"open":          cmdOpen,
	"kill":          cmdKill,
	"skip":          cmdSkip,
	"kick":          cmdKick,
	"state":         cmdState,
	"ranking":       cmdRanking,
	"stats":         cmdStats,
	"settings":      cmdConfig,
	"importranking": cmdImportRanking,
	"reset":         cmdReset,
	"help":          cmdHelp,
	"x1new":         cmdX1New,
	"x1history":     cmdX1Hist,
	"swap":          cmdSwap,
}

var commandSpelling = map[commandID]string{
	cmdNew:           "/newgame",
	cmdJoin:          "/join",
	cmdStart:         "/start",
	cmdLeave:         "/leave",
	cmdClose:         "/close",
	cmdOpen:          "/open",
	cmdKill:          "/kill",
	cmdSkip:          "/skip",
	cmdKick:          "/kick",
	cmdState:         "/state",
	cmdRanking:       "/ranking",
	cmdStats:         "/stats",
	cmdConfig:        "/settings",
	cmdImportRanking: "/importranking",
	cmdReset:         "/reset",
	cmdHelp:          "/help",
	cmdX1New:         "/x1new",
	cmdX1Hist:        "/x1history",
	cmdSwap:          "/swap",
}

// Menu descriptions come from the i18n catalog; command names stay
// English in every language.
var commandDescKeys = map[commandID]i18n.Key{
	cmdNew:           i18n.DescNew,
	cmdJoin:          i18n.DescJoin,
	cmdStart:         i18n.DescStart,
	cmdLeave:         i18n.DescLeave,
	cmdClose:         i18n.DescClose,
	cmdOpen:          i18n.DescOpen,
	cmdKill:          i18n.DescKill,
	cmdSkip:          i18n.DescSkip,
	cmdKick:          i18n.DescKick,
	cmdState:         i18n.DescState,
	cmdRanking:       i18n.DescRanking,
	cmdStats:         i18n.DescStats,
	cmdConfig:        i18n.DescSettings,
	cmdImportRanking: i18n.DescImport,
	cmdReset:         i18n.DescReset,
	cmdHelp:          i18n.DescHelp,
	cmdX1New:         i18n.DescX1New,
	cmdX1Hist:        i18n.DescX1Hist,
}

func commandDescription(lang i18n.Lang, id commandID) string {
	if key, ok := commandDescKeys[id]; ok {
		return i18n.T(lang, key)
	}
	return ""
}

var groupMenuOrder = []commandID{
	cmdNew, cmdJoin, cmdStart, cmdLeave, cmdClose, cmdOpen,
	cmdKill, cmdSkip, cmdKick, cmdState, cmdRanking, cmdStats,
	cmdConfig, cmdImportRanking, cmdReset, cmdX1New, cmdX1Hist, cmdHelp,
}

func resolveCommand(raw string) (commandID, bool) {
	id, ok := commandNames[strings.ToLower(strings.TrimSpace(raw))]
	return id, ok
}

func commandName(id commandID) string {
	if name, ok := commandSpelling[id]; ok {
		return name
	}
	return string(id)
}

func commandList(lang i18n.Lang) []telego.BotCommand {
	commands := make([]telego.BotCommand, 0, len(groupMenuOrder))
	for _, id := range groupMenuOrder {
		commands = append(commands, telego.BotCommand{
			Command:     strings.TrimPrefix(commandName(id), "/"),
			Description: commandDescription(lang, id),
		})
	}
	return commands
}

func groupCommandNames() []string {
	names := make([]string, 0, len(groupMenuOrder))
	for _, id := range groupMenuOrder {
		names = append(names, strings.TrimPrefix(commandName(id), "/"))
	}
	return names
}

func privateCommandList(lang i18n.Lang) []telego.BotCommand {
	return []telego.BotCommand{
		{Command: "start", Description: i18n.T(lang, i18n.DescStartPrivate)},
		{Command: "help", Description: commandDescription(lang, cmdHelp)},
		{Command: "ranking", Description: i18n.T(lang, i18n.DescRankingPrivate)},
		{Command: "stats", Description: i18n.T(lang, i18n.DescStatsPrivate)},
		{Command: "x1new", Description: commandDescription(lang, cmdX1New)},
		{Command: "x1history", Description: commandDescription(lang, cmdX1Hist)},
	}
}
