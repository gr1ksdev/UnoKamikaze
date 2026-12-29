package i18n

// Portuguese is the source language: new texts are written here first, in
// the bot's own voice, then translated.
var catalogPT = map[Key]string{
	WelcomeTitle: "👋 Bem-vindo ao UnoKamikaze!",
	WelcomeBody:  "UNO direto no grupo do Telegram: crie uma partida, chame a galera e zere sua mão antes de todo mundo.",
	WelcomeSteps: "1. Adicione o bot a um grupo.\n" +
		"2. No grupo, crie uma partida com /newgame ou entre numa em andamento com /join.\n" +
		"3. Com pelo menos dois jogadores, inicie com /start e jogue suas cartas pelo menu inline.",

	BtnAddGroup:  "➕ Adicionar a um grupo",
	BtnHowToPlay: "🃏 Como jogar",
	BtnCommands:  "📖 Comandos",
	BtnLanguage:  "🌐 Idioma",

	HowToTitle: "🃏 Como jogar",
	HowToIntro: "Jogadores podem entrar a qualquer momento, a menos que o lobby esteja fechado com /close. Para sair, use /leave. Sem ação no prazo do turno (2 min por padrão), o turno é pulado automaticamente; /skip também pode ser usado.",
	HowToHand:  "Toque em 🃏 <b>Suas cartas</b> na mensagem da partida, digite %s no campo de mensagem e aperte espaço, ou toque em <b>via %s</b> ao lado das mensagens. Você verá suas cartas (as cinzas não podem ser jogadas agora), opções extras como comprar e a opção <b>?</b> para ver o estado atual. Toque em uma opção para executar a ação.",

	RulesTitle:   "📜 Regras",
	RuleGoal:     "• <b>Objetivo:</b> zerar a mão. A partida segue até restar um jogador; a ordem de saída define a colocação.",
	RuleCards:    "• <b>Cartas:</b> 7 por jogador. Jogue uma carta da cor ativa ou com o mesmo número/símbolo. Coringa e +4 escolhem a cor.",
	RuleDraw:     "• <b>Comprar:</b> sem jogada, compre 1 carta. Depois de comprar, jogue a carta comprada se ela servir ou passe a vez manualmente. Uma compra por turno.",
	RuleEffects:  "• <b>Efeitos:</b> 🚫 pula o próximo; 🔄 inverte a direção (com 2 jogadores, funciona como 🚫); +2 e +4 fazem o próximo comprar e perder a vez.",
	RuleStacking: "• <b>Empilhamento:</b> +2 sobre +2, +4 sobre +4, +4 sobre +2 e +2 da cor escolhida sobre +4. Quem não empilhar compra o total acumulado.",
	RuleBluff:    "• <b>Blefe do +4:</b> o alvo pode contestar no menu. Se o autor tinha a cor ativa, ele compra a penalidade; se não tinha, quem contestou compra a penalidade + 2 cartas.",
	RuleSwap:     "• <b>🔀 Trocar cartas:</b> escolha um alvo (ou manter a mão) e uma cor. O alvo decide no menu: entregar a mão, bloquear com o 🚫 da cor escolhida (perde a próxima vez) ou deixar o prazo acabar — a troca acontece.",
	RuleUno:      "• <b>UNO:</b> anunciado automaticamente quando alguém fica com 1 carta.",
	RuleTime:     "• <b>Tempo:</b> sem ação no prazo, o turno é pulado; cada pulo reduz o cronômetro daquele jogador (piso de 15s). /skip do próprio jogador é livre; de terceiros, só após o prazo.",
	RuleLimits:   "• <b>Limites:</b> até 10 jogadores por partida e 1 partida ativa por grupo.",
	RuleRanking:  "• <b>Ranking:</b> mensal por grupo; /settings alterna entre Vitória e Colocação e liga/desliga a carta 🔀 no grupo.",

	CommandsTitle:       "📖 UnoKamikaze — Comandos",
	CommandsGroupHint:   "Em grupos, mencionar o bot: %s.",
	CommandsPrivateHint: "No privado, o sufixo é opcional.",
	HelpFooter:          "🇧🇷 Esta é uma versão brasileira desenvolvida em Go (Golang), baseada no @unopybot.",

	LanguageTitle:   "🌐 Idioma",
	LanguagePrompt:  "Escolha o idioma do bot para você:",
	LanguageChanged: "Idioma alterado para português 🇧🇷",

	GroupOnlyWarning: "⚠️ Este comando só pode ser utilizado em grupos. Adicione o bot a um grupo para jogar!\n\nUse %s para mais instruções.",

	DescStartPrivate:   "Conhecer o UnoKamikaze",
	DescRankingPrivate: "Ver seus rankings mensais",
	DescStatsPrivate:   "Ver suas estatísticas",
	DescNew:            "Criar uma nova partida de UNO",
	DescJoin:           "Entrar na partida de UNO",
	DescStart:          "Iniciar a partida",
	DescLeave:          "Sair da partida em andamento",
	DescClose:          "Impede novos jogadores de entrar",
	DescOpen:           "Permite novas entradas",
	DescKill:           "Cancelar a partida",
	DescSkip:           "Pular o turno do jogador atual",
	DescKick:           "Expulsar um jogador da partida",
	DescState:          "Ver o estado atual da partida",
	DescRanking:        "Ver o ranking acumulado do grupo",
	DescStats:          "Ver suas estatísticas no grupo",
	DescSettings:       "Configurar ranking e a carta 🔀 do grupo",
	DescImport:         "Importar ranking mensal legado no grupo",
	DescReset:          "Limpa partidas perdidas ou inacabadas",
	DescHelp:           "Ver comandos e instruções",
	DescX1New:          "Criar um duelo 1x1 no grupo",
	DescX1Hist:         "Ver seu histórico de duelos",
}
