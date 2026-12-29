package i18n

var catalogES = map[Key]string{
	WelcomeTitle: "👋 ¡Bienvenido a UnoKamikaze!",
	WelcomeBody:  "UNO directo en tu grupo de Telegram: crea una partida, llama a tu gente y vacía tu mano antes que todos.",
	WelcomeSteps: "1. Añade el bot a un grupo.\n" +
		"2. En el grupo, crea una partida con /newgame o entra en una en curso con /join.\n" +
		"3. Con al menos dos jugadores, inicia con /start y juega tus cartas desde el menú inline.",

	BtnAddGroup:  "➕ Añadir a un grupo",
	BtnHowToPlay: "🃏 Cómo jugar",
	BtnCommands:  "📖 Comandos",
	BtnLanguage:  "🌐 Idioma",

	HowToTitle: "🃏 Cómo jugar",
	HowToIntro: "Los jugadores pueden entrar en cualquier momento, salvo que el lobby esté cerrado con /close. Para salir, usa /leave. Sin acción dentro del plazo del turno (2 min por defecto), el turno se salta automáticamente; /skip también se puede usar.",
	HowToHand:  "Toca 🃏 <b>Tus cartas</b> en el mensaje de la partida, escribe %s en el campo de mensaje y pulsa espacio, o toca <b>via %s</b> junto a los mensajes. Verás tus cartas (las grises no se pueden jugar ahora), opciones extra como robar y la opción <b>?</b> para ver el estado actual. Toca una opción para ejecutarla.",

	RulesTitle:   "📜 Reglas",
	RuleGoal:     "• <b>Objetivo:</b> vaciar la mano. La partida sigue hasta que quede un jugador; el orden de salida define la clasificación.",
	RuleCards:    "• <b>Cartas:</b> 7 por jugador. Juega una carta del color activo o con el mismo número/símbolo. El comodín y el +4 eligen el color.",
	RuleDraw:     "• <b>Robar:</b> sin jugada, roba 1 carta. Después de robar, juega la carta robada si sirve o pasa el turno manualmente. Un robo por turno.",
	RuleEffects:  "• <b>Efectos:</b> 🚫 salta al siguiente; 🔄 invierte la dirección (con 2 jugadores, funciona como 🚫); +2 y +4 hacen que el siguiente robe y pierda el turno.",
	RuleStacking: "• <b>Acumulación:</b> +2 sobre +2, +4 sobre +4, +4 sobre +2 y +2 del color elegido sobre +4. Quien no acumule roba el total acumulado.",
	RuleBluff:    "• <b>Farol del +4:</b> el objetivo puede desafiar en el menú. Si el autor tenía el color activo, roba la penalización; si no, quien desafió roba la penalización + 2 cartas.",
	RuleSwap:     "• <b>🔀 Intercambiar cartas:</b> elige un objetivo (o quedarte tu mano) y un color. El objetivo decide en el menú: entregar su mano, bloquear con el 🚫 del color elegido (pierde su próximo turno) o dejar que el plazo acabe — el intercambio ocurre.",
	RuleUno:      "• <b>UNO:</b> se anuncia automáticamente cuando alguien se queda con 1 carta.",
	RuleTime:     "• <b>Tiempo:</b> sin acción en el plazo, el turno se salta; cada salto reduce el cronómetro de ese jugador (mínimo de 15s). /skip del propio jugador es libre; de terceros, solo tras el plazo.",
	RuleLimits:   "• <b>Límites:</b> hasta 10 jugadores por partida y 1 partida activa por grupo.",
	RuleRanking:  "• <b>Ranking:</b> mensual por grupo; /settings alterna entre Victoria y Clasificación y activa/desactiva la carta 🔀 en el grupo.",

	CommandsTitle:       "📖 UnoKamikaze — Comandos",
	CommandsGroupHint:   "En grupos, menciona al bot: %s.",
	CommandsPrivateHint: "En privado, el sufijo es opcional.",
	HelpFooter:          "🇧🇷 Una versión brasileña desarrollada en Go (Golang), basada en @unopybot.",

	LanguageTitle:   "🌐 Idioma",
	LanguagePrompt:  "Elige el idioma del bot para ti:",
	LanguageChanged: "Idioma cambiado a español 🇪🇸",

	GroupOnlyWarning: "⚠️ Este comando solo se puede usar en grupos. ¡Añade el bot a un grupo para jugar!\n\nUsa %s para más instrucciones.",

	DescStartPrivate:   "Conocer UnoKamikaze",
	DescRankingPrivate: "Ver tus rankings mensuales",
	DescStatsPrivate:   "Ver tus estadísticas",
	DescNew:            "Crear una nueva partida de UNO",
	DescJoin:           "Entrar en la partida de UNO",
	DescStart:          "Iniciar la partida",
	DescLeave:          "Salir de la partida en curso",
	DescClose:          "Impide que entren nuevos jugadores",
	DescOpen:           "Permite nuevas entradas",
	DescKill:           "Cancelar la partida",
	DescSkip:           "Saltar el turno del jugador actual",
	DescKick:           "Expulsar a un jugador de la partida",
	DescState:          "Ver el estado actual de la partida",
	DescRanking:        "Ver el ranking acumulado del grupo",
	DescStats:          "Ver tus estadísticas en el grupo",
	DescSettings:       "Configurar ranking y la carta 🔀",
	DescImport:         "Importar ranking mensual antiguo",
	DescReset:          "Limpia partidas perdidas o sin terminar",
	DescHelp:           "Ver comandos e instrucciones",
	DescX1New:          "Crear un duelo 1x1 en el grupo",
	DescX1Hist:         "Ver tu historial de duelos",
}
