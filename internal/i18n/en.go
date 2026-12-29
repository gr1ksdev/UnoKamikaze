package i18n

var catalogEN = map[Key]string{
	WelcomeTitle: "👋 Welcome to UnoKamikaze!",
	WelcomeBody:  "UNO right inside your Telegram group: create a game, call your friends and empty your hand before everyone else.",
	WelcomeSteps: "1. Add the bot to a group.\n" +
		"2. In the group, create a game with /newgame or join one in progress with /join.\n" +
		"3. With at least two players, start with /start and play your cards from the inline menu.",

	BtnAddGroup:  "➕ Add to a group",
	BtnHowToPlay: "🃏 How to play",
	BtnCommands:  "📖 Commands",
	BtnLanguage:  "🌐 Language",

	HowToTitle: "🃏 How to play",
	HowToIntro: "Players can join at any time, unless the lobby is closed with /close. To leave, use /leave. If you take no action within the turn time limit (2 min by default), your turn is skipped automatically; /skip can also be used.",
	HowToHand:  "Tap 🃏 <b>Your cards</b> on the game message, type %s in the message field and press space, or tap <b>via %s</b> next to the messages. You will see your cards (grey ones cannot be played now), extra options such as drawing, and the <b>?</b> option to see the current state. Tap an option to play it.",

	RulesTitle:   "📜 Rules",
	RuleGoal:     "• <b>Goal:</b> empty your hand. The game goes on until one player remains; the order players go out sets the final standings.",
	RuleCards:    "• <b>Cards:</b> 7 per player. Play a card of the active color or with the same number/symbol. Wild and +4 choose the color.",
	RuleDraw:     "• <b>Drawing:</b> with no play, draw 1 card. After drawing, play the drawn card if it fits or pass manually. One draw per turn.",
	RuleEffects:  "• <b>Effects:</b> 🚫 skips the next player; 🔄 reverses direction (with 2 players, it works as 🚫); +2 and +4 make the next player draw and lose their turn.",
	RuleStacking: "• <b>Stacking:</b> +2 on +2, +4 on +4, +4 on +2 and a +2 of the chosen color on +4. Whoever does not stack draws the accumulated total.",
	RuleBluff:    "• <b>+4 bluff:</b> the target can challenge in the menu. If the player had the active color, they draw the penalty; if not, the challenger draws the penalty + 2 cards.",
	RuleSwap:     "• <b>🔀 Swap hands:</b> pick a target (or keep your hand) and a color. The target decides in the menu: hand over their cards, block with the 🚫 of the chosen color (and lose their next turn), or let the timer run out — the swap happens.",
	RuleUno:      "• <b>UNO:</b> announced automatically when someone is down to 1 card.",
	RuleTime:     "• <b>Time:</b> no action in time means your turn is skipped; each skip shrinks that player's timer (15s floor). /skip by the player themself is free; by others, only after the time limit.",
	RuleLimits:   "• <b>Limits:</b> up to 10 players per game and 1 active game per group.",
	RuleRanking:  "• <b>Ranking:</b> monthly per group; /settings switches between Victory and Placement and toggles the 🔀 card in the group.",

	CommandsTitle:       "📖 UnoKamikaze — Commands",
	CommandsGroupHint:   "In groups, mention the bot: %s.",
	CommandsPrivateHint: "In private chat, the suffix is optional.",
	HelpFooter:          "🇧🇷 A Brazilian version developed in Go (Golang), based on @unopybot.",

	LanguageTitle:   "🌐 Language",
	LanguagePrompt:  "Choose the bot language for you:",
	LanguageChanged: "Language set to English 🇬🇧",

	GroupOnlyWarning: "⚠️ This command can only be used in groups. Add the bot to a group to play!\n\nUse %s for more instructions.",

	DescStartPrivate:   "Meet UnoKamikaze",
	DescRankingPrivate: "See your monthly rankings",
	DescStatsPrivate:   "See your statistics",
	DescNew:            "Create a new UNO game",
	DescJoin:           "Join the UNO game",
	DescStart:          "Start the game",
	DescLeave:          "Leave the game in progress",
	DescClose:          "Stop new players from joining",
	DescOpen:           "Allow new players to join",
	DescKill:           "Cancel the game",
	DescSkip:           "Skip the current player's turn",
	DescKick:           "Kick a player from the game",
	DescState:          "See the current game state",
	DescRanking:        "See the group's accumulated ranking",
	DescStats:          "See your statistics in the group",
	DescSettings:       "Configure ranking and the 🔀 card",
	DescImport:         "Import a legacy monthly ranking",
	DescReset:          "Clear lost or unfinished games",
	DescHelp:           "See commands and instructions",
	DescX1New:          "Create a 1x1 duel in the group",
	DescX1Hist:         "See your duel history",
}
