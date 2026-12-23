# UnoKamikaze V2 — engine (Milestone 1)

## V3 — Regras da Casa (modo único) (2026-11-16)

As Regras da Casa são o único modo do produto. O grupo não guarda mais um modo padrão e
`/newgame` ignora seus argumentos. A engine continua expondo `ClassicRules()` e
`BotRules()` para os testes; apenas a superfície de produto colapsa.

`CaseiroRules()` continua sendo `BotRules()` com três ajustes:

- `StackWildDrawFourOnTwo = true` — `+4` responde a `+2` pendente;
- `StackDrawTwoOnWildFour = true` — `+2` da cor escolhida responde a `+4`;
- `AllowSwapHands = true` — baralho com 109 cartas.

O empilhamento de `+4` sobre `+4` pendente vem do `BotRules()` e vale
**independentemente da cor escolhida** antes: dois `+4` acumulam 8 cartas, e o
`+4` empilhado continua contestável por blefe. Fora de uma penalidade pendente,
`NoWildOnWild` continua impedindo coringa sobre coringa.

### Atualização — terminar com coringa (2026-11-30)

Wild e +4 podem ser a última carta em todos os presets (`BotRules()` passou a
`NoWildFinish=false`; `CaseiroRules()` herda, e `ClassicRules()` já permitia):

- Com **3+ jogadores ativos**, a carta abre `ChoosingColor` como de costume; ao
  resolver a cor, o autor sai em colocação e a partida continua.
- Com **apenas 2 jogadores ativos**, a escolha de cor é pulada: a cor ativa
  anterior é mantida, o efeito terminal do +4 segue o mesmo cálculo de
  `resolveChoice` (contador quando há empilhamento; compra quando não há) e
  `completePlay` encerra a partida. Não há janela de blefe — quem jogou a
  última carta não tem cartas restantes que possam provar blefe.

A contagem é a de assentos ativos no momento da jogada, congelada naquele
instante; uma saída durante a escolha de cor não cancela o `Pending` já criado.
`SwapHands` como última carta continua encerrando imediatamente, sem escolhas.

### Atualização — decisão da vítima na troca (2026-11-23)

A troca de mãos não é mais resolvida inteiramente em `ChooseColor`. Com alvo
selecionado, a cor abre a fase `BlockingSwap` e a vítima decide fora da vez:

- `PassHand` — entrega as próprias cartas; a engine completa a transferência
  atômica com a cor já escolhida e emite `HandsPassed` + `HandsSwapped`.
- `BlockSwap` — exige o 🚫 (`Skip`) da cor escolhida na mão da vítima; a carta
  vai para o descarte, a troca é cancelada, a cor permanece e `SkipNextFor`
  faz a vítima perder a próxima vez em que a vez chegaria nela. Se for a última
  carta, a vitória normal prevalece.
- `AllowSwap` — saída de timeout, também completa a troca; ninguém fica preso.

A janela abre sempre que há alvo, mesmo sem o 🚫 na mão da vítima. O prazo usa
o timeout de turno; a saída da vítima cancela a transferência e retoma o turno
após o autor. As revisões continuam estritas: jogar `r+1`, alvo/manter `r+2`,
cor `r+3`, decisão `r+4`. Nenhum evento nem view pública revela as cartas da
vítima durante a janela.

Correções da auditoria (2026-11-30): `SkipNextFor` é uma lista — bloqueios de
vítimas diferentes acumulam e são consumidos na ordem em que a vez as alcança;
sair (ou ser expulso) com skip bancado limpa a entrada em vez de travar a
saída. Quem está decidindo em `ChoosingPlayer`, `ChoosingColor` ou
`BlockingSwap` também pode sair/ser expulso: a escolha pendente é cancelada
(sem transferência nem penalidade do +4 ainda não resolvida), a cor anterior
é mantida e a vez passa ao próximo jogador.

## Atualização — apresentação e empilhamento das Regras da Casa (2026-09-25)

- O estado público do Telegram indica a direção somente pelas setas entre os
  jogadores. A linha textual `Direção: ...` foi removida por ser redundante.
- No Regras da Casa, um `+4` **pode** responder a outro `+4` pendente, qualquer
  que seja a cor escolhida. A carta só aparece como indisponível se o jogador
  estiver resolvendo uma escolha de cor.
- As respostas cruzadas das Regras da Casa permanecem: `+2 → +4` acumula seis cartas e
  um `+2` da cor escolhida pode responder a um `+4`.

## Atualização — Trocar cartas nas Regras da Casa (2026-09-28)

Esta seção descreve a feature atual da V2; as seções da Milestone 1 abaixo
registram o contrato inicial e não substituem as regras atuais dos modos do bot.

- `CaseiroRules()` habilita `AllowSwapHands`; o inventário padrão recebe uma
  `SwapHands` sem cor, totalizando 109 cartas. `ClassicDeck()` e os modos
  `ClassicRules()`/`BotRules()` continuam com 108, sem a nova carta.
- Jogar `SwapHands` descarta a carta. Se restarem cartas, abre `ChoosingPlayer`:
  `ChoosePlayer` seleciona outro jogador ativo; `KeepHand` mantém a própria mão.
  Ambas abrem `ChoosingColor`, sem transferir cartas nem avançar turno.
- `ChooseColor` resolve a troca opcional, define a cor ativa e avança o turno na
  mesma transição atômica. A troca inclui todas as cartas restantes após o descarte,
  preservando IDs físicos, assentos e direção. Manter não transfere cartas.
- Cada ação aceita tem sua revisão: jogar `r+1`, alvo/manter `r+2`, cor `r+3`.
  `ColorChoice.SwapHands` identifica o efeito; `SwapTarget == 0` representa manter.
- Como **última carta**, encerra o jogador imediatamente pelo fluxo normal de
  colocações. Não abre escolhas, não troca nem transfere mão vazia. Se a partida
  continuar, mantém a cor anterior. (Desde 2026-11-30, Wild/+4 também podem
  terminar a partida — ver "terminar com coringa" acima.)
- Continua proibida sobre coringa (incluindo outra troca), sob penalidades e como
  carta inicial da mesa. Continua exclusiva das Regras da Casa na configuração do bot.
- UNO é anunciado ao resolver a cor: para ambos que ficarem com uma carta na troca,
  ou para o autor que mantiver uma carta. Não há anúncio provisório no descarte.
- Enquanto escolhe, o autor não pode jogar, comprar, passar ou sair. Demais saídas
  e entradas seguem as regras existentes e invalidam tokens pela revisão. Se o
  alvo selecionado sair antes da cor, volta a `ChoosingPlayer`, sem alvo substituto
  nem transferência. Encerramento por saída/cancelamento limpa escolhas normalmente.
- `TURN_TIMEOUT` não intervém em `ChoosingPlayer` nem `ChoosingColor`: abandono
  mantém a política atual, sem escolha automática ou expiração nova.
- Em `TakingTurn`, o tempo do jogador começa em `TURN_TIMEOUT` e perde
  `SKIP_TIME_PENALTY` a cada pulo, com piso de `MIN_TURN_TIME`. O pulo obriga o
  pulado a comprar uma carta (baralho vazio: apenas avança) e o jogador continua
  na partida. Qualquer participante pode pedir `/skip`, mas terceiros só depois
  do prazo; o jogador da vez pode se pular quando quiser. Administradores não
  têm atalho. Uma ação válida do jogador zera a penalidade acumulada.
- `HandsSwapped` só é emitido na transferência real; `HandKept` distingue a opção
  de manter. Eventos não revelam IDs de cartas das mãos.
- Alternar modo no lobby reconstrói somente o inventário padrão, antes da
  distribuição. `WithDeck` marca `State.CustomDeck` e preserva inventário/ordem
  personalizados, inclusive após serializar/restaurar snapshots. Desabilitar a
  regra com uma carta de troca num deck personalizado é recusado atomicamente.
- Ranks, ações e fases novas foram acrescentados ao fim das enumerações, mantendo
  os valores anteriores. Snapshots com a nova carta exigem uma versão compatível.


A mão do jogador é privada e acessada digitando @usernamebot no campo de mensagem do Telegram.

Esta milestone entrega apenas `internal/uno`. O adapter Telegram ainda é o V1;
nenhum comando passa a usar a engine nova automaticamente. `go run .` continua
executando o V1, com seu token e PostgreSQL. A engine pode ser utilizada sem ambos.

## API e responsabilidades

```go
import "github.com/gr1ksdev/UnoKamikaze/internal/uno"

g, err := uno.NewGame("round-1", uno.BotRules())
// Tratar err antes de continuar.
r, err := g.Apply(uno.Action{Type: uno.JoinGame, PlayerID: 1, Revision: 0})
// Tratar err; r.Revision passa a ser a versão para a próxima ação.
_ = r
```

- `NewGame(id, rules, options...)` cria um lobby com 108 cartas, ou 109 quando `AllowSwapHands` está habilitada.
- `Apply(Action) (Result, error)` é a única entrada para mutações.
- `StartGame` exige `DealerID` de um participante ativo e ao menos dois jogadores.
- `Snapshot()` fornece uma cópia profunda serializável; **contém mãos privadas**.
- `Restore(state, shuffler)` valida e copia um snapshot confiável do servidor.
- `CanPlay(playerID, cardID)` usa as mesmas regras de `PlayCard`, sem efeitos colaterais.
- `CanPlayDrawFour(hand, activeColor)` verifica isoladamente a restrição de cor.
- `WithDeck(cards)` injeta inventário e ordem; a primeira carta do slice é a próxima compra.
- `WithShuffler(func([]CardID))` permite testes determinísticos. Usar função vazia
  para preservar a ordem. O shuffler deve apenas permutar IDs, sem guardar o slice.

O estado guarda IDs físicos em mãos/pilhas, um catálogo de cartas, jogadores
registrados, ordem ativa, direção, cor ativa, carta comprada no turno, pendência de
cor, revision e colocações. Não há ponteiros de jogador em anel, mutex, timer,
configuração global, Telegram, SQL ou rede no estado.

O serviço M2 autoriza início/cancelamento com Actor de um adapter confiável.
A engine verifica participação nas ações de jogador, fase, turno, posse e regras.
Start/Cancel aceitam solicitante positivo não participante; Start mantém dealer
ativo e mínimo de jogadores. IDs não são credenciais. Snapshot nunca deve ser
aceito de um jogador ou enviado inteiro a renderer: internal/game fornece views
públicas e privadas autorizadas. Ver [contrato M2](v2-application.md).

### Atomicidade e concorrência

Cada ação aceita incrementa revision uma vez, inclusive entrada/saída do lobby,
compra, passagem e escolha de cor. Revision diferente da atual é recusada. Uma
falha retorna `Result{}` e erro reconhecível por `errors.Is`, sem alterar estado,
inventário ou revision. A engine aplica a ação em uma cópia, valida e só então
substitui o estado. RNG é dependência runtime: sua sequência interna não é
revertida numa falha nem serializada. Deck/pilhas já materializados são preservados.

A mesma instância de `Game` requer acesso serializado, inclusive para consultas.
A Milestone 2 fornece mutex privado por partida no manager. Engines distintas
não compartilham estado de jogo. Não há promessa de persistência durável nesta
entrega; snapshots demonstram que recuperação futura é possível.

## Regras de cartas

Base: [manual Classic Mattel W2085](https://service.mattel.com/instruction_sheets/W2085.pdf).
Distribuição de sete cartas, em rodadas a partir do jogador após o dealer.
Combinação por cor ou rank; Wild escolhe cor. Compra voluntária é permitida:
somente a carta comprada pode ser jogada em seguida. Se ela não for jogável, o
turno avança; se for, o jogador pode jogá-la ou passar. Não pode comprar novamente.

+2 e +4 fazem o alvo comprar e perder o turno, sem empilhar. +4 exige ausência da
cor ativa na mão inteira, inclusive após compra. Cor fica no estado da rodada,
nunca na carta física. Efeitos da última carta são resolvidos antes do término.

Na abertura, Skip pula o primeiro jogador; +2 também cobra duas; Reverse faz o
dealer começar na direção inversa; Wild pede cor ao primeiro jogador sem avançar
seu turno. +4 é devolvido à pilha: procura-se a próxima carta elegível e embaralha-se
o restante; a busca é finita para decks de teste sem carta inicial elegível.

[Regra a dois da Mattel](https://service.mattel.com/instruction_sheets/J3723-0824.pdf):
Reverse equivale a Skip, retornando a vez ao autor. Não são importadas as cartas
extras específicas daquela edição.

## Adaptações e políticas explícitas

| Política | ClassicRules | BotRules |
|---|---|---|
| Encerramento | Primeiro a zerar | Continua por colocação até restar um |
| Entrada durante o jogo | Não | Sim |
| Regras das cartas | Classic | Classic |
| Anúncio de UNO | Automático | Automático |
| +4 ilegal | Bloqueado | Bloqueado |

`Rules` contém apenas `EndPolicy` e `AllowLateJoin`; não há flags fictícias para
modos ainda inexistentes. `BotRules` preserva a dinâmica de participação escolhida
pelo usuário, não todos os desvios de regra do V1. Empilhamento, proibição de
terminar com Wild e proibição de Wild sobre Wild não foram portados.

- Até dez participantes **registrados** por jogo, inclusive quem saiu/terminou.
  Não há reentrada com o mesmo ID; isso evita ganhar repetidamente na mesma rodada.
- Entrada tardia compra sete cartas atomicamente e ocupa o assento imediatamente
  anterior ao atual na direção do jogo, mantendo o turno e o alvo de +4 pendente.
- Quem zera recebe `PlayerWon` e colocação, sai da rotação e permanece no histórico.
- Último restante recebe colocação com `WentOut=false`; não há falsa emissão de
  `PlayerWon`. Ranking futuro deve distinguir esse resultado de zerar a mão.
- Saída devolve cartas abaixo do topo do descarte e ajusta o turno sem pular
  indevidamente. O último restante por saída termina com motivo `departure`.
- Autor de escolha de cor pendente precisa resolvê-la antes de sair. Outros podem
  sair; se sair o alvo do +4, o próximo ativo assume o alvo. Se só restar o autor,
  encerra-se por saída e limpa-se a pendência.
- Último Wild aguarda escolha de cor antes de confirmar colocação e efeito.
- Cancelamento aceita solicitante positivo, inclusive não participante, sujeito
  à autorização do responsável na aplicação M2. Termina sem atribuir nova vitória
  e limpa a pendência; também funciona em lobby vazio.
- UNO é anunciado automaticamente quando uma jogada deixa uma carta, conforme
  escolha do usuário; denúncia e penalidade por esquecimento ficam fora da engine inicial.

### Falta de cartas

Reciclar somente o descarte abaixo da carta superior. Toda compra verifica a
quantidade disponível antes de executar. Se nem a reciclagem puder satisfazer a
compra, `ErrDeckEmpty` preserva a ação inteira. Não há compra parcial nem criação de
cartas. Essa política explícita para exaustão total também vale para +2, escolha
após +4, distribuição e entrada tardia. Num estado sem cartas suficientes, pode
ser necessário sair/kill pela camada de aplicação; a engine não inventa uma
regra de empate nem um baralho novo. A pendência após +4 continua recuperável.

## Eventos e privacidade

Eventos públicos incluem entrada/saída, início, carta jogada, quantidade comprada,
pulo, direção, cor, turno, UNO, colocação e término. `CardsDrawn` não inclui IDs ou
valores das cartas. Um resultado representa uma única revision mesmo quando
contém vários eventos. O renderer deve tratar `GameFinished` sem publicar um novo
turno. Ranking futuro consumirá resultados de maneira idempotente por jogo e
revision; não existe event sourcing aqui.

## Challenge e próximos passos

Challenge não foi implementado, por escolha do usuário. +4 ilegal é bloqueado.
`ColorChoice` guarda autor, alvo, cor anterior e quantidade, e a restrição pura
pode ser reutilizada. Challenge real exigirá uma fase de contestação e captura de
evidência **no momento da jogada**, além das penalidades; nunca durante uma query.

M2 entregue: manager/serviço, views privadas, locks e histórico público limitado.
MemoryRepository adiado para evitar segunda fonte de verdade; ver contrato M2.
M3: Telegram seguro,
seleção multigrupo, tokens opacos, configuração, logs, shutdown, README e Docker.
M4: refinamento inline/filtros. M5: Match, ranking, modos e administração.
M6: persistência durável se necessária. Match/MD e pontuação acumulada não pertencem
às regras de uma rodada.

## Verificação

```bash
gofmt -w internal/uno
go build ./...
go test ./...
go test -race ./...
go vet ./...
```

Testes determinísticos cobrem regras, abertura, efeitos finais, erros sem mutação,
IDs físicos, descarte, políticas de participação/colocação, snapshots e recuperação.
Incluem 40 partidas completas com seeds fixas. Testes concorrentes da mesma partida
estão em internal/game na M2. Nenhum teste conecta Telegram ou PostgreSQL.
