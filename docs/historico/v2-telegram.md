# UnoKamikaze V2 — Telegram Adapter (Milestone 3)

## Atualizações v3 (2026-11-23, homologação pendente)

- **Comandos ingleses, textos portugueses.** O menu do Telegram é registrado
  nos escopos default/privado/grupo apenas com nomes ingleses e descrições em
  português; não há mais override por chat nem comandos em português.
- **Troca de mãos com decisão da vítima.** O narrador chama cada decisão pelo
  nome, sem linha de vez redundante: escolha do alvo, escolha da cor e a
  vítima na janela (`🔀 Ciclano, entregue sua mão ou bloqueie a troca:`). A
  vítima abre `@bot` e vê o sticker de passar (`PassHand`) primeiro, as cartas
  próprias em stickers — o 🚫 da cor bloqueia (`BlockSwap`) — e as demais em
  cinza. A janela é silenciosa no grupo quanto à mão da vítima: abre tenha ou
  não ela o 🚫, e nenhuma mensagem cita a carta de bloqueio nem a cor dela. O
  timeout completa a troca (`AllowSwap`).
- **`/stats` com pré-carregamento.** O comando recebe `⏳ Gerando seu card...`
  em resposta; a mensagem é apagada quando o card (ou fallback) chega. Card e
  aviso respondem ao mesmo comando, e o `file_id` em cache evita reupload.

## Resultado e ranking acumulado (2026-09-29, dev; homologação pendente)

Depois do commit de uma partida pontuada, são enviadas duas mensagens independentes:

```text
🏁 Partida encerrada

🥇 Freddy · +10,00 pts
🥈 Mezi · +5,00 pts
🥉 João · +0,00 pts
Carlos · fora do ranking
```

```text
🏆 Ranking do grupo

🥇 Ana · 20,00 pts
🥈 Freddy · 15,00 pts
🥉 Mezi · 15,00 pts
4. João · 0,00 pts
```

Os números são ilustrativos. A primeira mensagem usa os pontos calculados pelo
sistema/snapshot da partida; a segunda lê os totais de `player_group_stats`,
incluindo participantes históricos ausentes, como Ana. Legacy apresenta inteiros
(`+1 pt`, `+0 pts`), sem casas artificiais; Colocação usa centésimos com vírgula.
Posições históricas são únicas e sequenciais. Scores iguais são desempatados pela
melhor colocação na última partida elegível de cada jogador, depois pela conclusão
mais recente e pelo UserID crescente. Não é necessário terem jogado juntos.
A colocação da partida continua sendo a conquistada na engine. Somente o top 3 usa medalhas;
as demais posições aparecem como `4.`, `5.` etc.

`/ranking` usa o mesmo renderer, sem exigir admin, sem buscar membros no Telegram
e sem misturar grupos. Está na ajuda e no menu de grupos. No privado, orienta
consultar em um grupo. Sem stats válidas: “Ainda não há partidas pontuadas neste grupo.”
Mensagens grandes preservam linhas completas até 4000 unidades UTF-16 e informam
`… e mais N jogadores.`. Nomes são escapados para HTML, preservando Unicode.

Falha no commit mantém o encerramento sem ganhos e o retry existente. Commit
idempotente não repete notificações. Falha na leitura do ranking após commit
informa indisponibilidade, sem fingir ranking vazio nem refazer pontuação.

Homologar manualmente antes de publicar:

1. Consultar `/ranking` em grupo vazio, em privado e como membro sem admin.
2. Concluir duas partidas Colocação e conferir resultado separado dos totais acumulados.
3. Conferir histórico de quem não participou da segunda partida e isolamento de outro grupo.
4. Repetir em grupo Legacy; conferir inteiros, pluralização e posições únicas nos empates, pela última colocação elegível e data de conclusão.
5. Conferir abandono definitivo como “fora do ranking” e reentrada elegível normal.
6. Conferir nomes Unicode/HTML, posições a partir de `4.` e aviso de jogadores omitidos.

Nenhuma publicação ou deploy faz parte desta entrega.

## Gameplay UX Polish (2026-09-26, somente dev)

- `/close` e `/open`: controle exclusivo do responsável, incluindo owner
  observador, no lobby ou durante a partida; respostas idempotentes. `/join`
  recusa sala trancada sem efeitos. Ajuda e registro de comandos incluem ambos.
- Estado compacto: topo, cor somente para cartas sem cor própria, compra acumulada,
  classificação, ação atual e ordem ativa. Classificação usa medalhas nos três
  primeiros lugares e números a partir do quarto; encerramento tem um único título.
- Ação, efeitos reais e resultado aparecem em linhas separadas. PlayerLink preserva
  UserID do responsável atual e BotID para demais jogadores, com escaping HTML.
- A ordem exibida começa no jogador atual e caminha no sentido vigente, sempre
  usando `→` como próximo da sequência. Isso substitui a exibição física do slice.
  Na engine auditada, late join já era inserido na cauda lógica; regressões cobrem
  ambos os sentidos, Reverse, placements, várias entradas e preservação do turno.
- Inline, tokens, revisões, regras dos modos e Trocar cartas permanecem inalterados.

Aceite real pendente: conferir late join em ambos os sentidos, trancar/open
no lobby e durante partida, links, Wild/+4, efeitos, placements, escolha de alvo
e encerramento com dois jogadores. Testes automáticos não substituem esse aceite.


## Trocar cartas — exclusivo das Regras da Casa (2026-09-28)

O sticker `CAACAgEAAxkBAAER8VtqteJsR8-zG10NFeLTIZyxuZYsBQACBwkAAkkSsEU562tb90Ja3D0E`
representa a carta **🔀 Trocar cartas**. Depois de jogá-la, abrir **Suas cartas**
mostra os demais participantes ativos (`🔄 Trocar com Nome`) e
`➡️ Manter minha mão`. Após qualquer opção, abrir novamente mostra as quatro cores
no fluxo existente de Wild/+4. Só a escolha de cor resolve a troca ou manutenção e
passa a vez. Todas as decisões usam **InlineQuery → ChosenInlineResult**,
sem teclado de callbacks de gameplay e sem etapa anterior de Sim/Não.

Se for a última carta, encerra o jogador diretamente, sem alvo/manter ou cor.
A mensagem final distingue “trocou as mãos com Nome” de “manteve sua mão” e mostra
no estado público a nova cor. Stickers e identidade da carta permanecem iguais.

Somente quem jogou a carta recebe tokens de escolha; os demais veem a mensagem de
espera e o resumo privado da própria mão. Tokens são pessoais, opacos, de uso
único e vinculados à revisão. Um alvo que sair deixa de ser elegível, e menus
anteriores precisam ser reabertos. Se o alvo sair após ser selecionado, o autor
volta a escolher alvo/manter; nenhuma troca inválida ou automática é aplicada. O responsável pela escolha recebe a menção
real; os demais nomes seguem a política de links ao bot.

O sticker cinza
`CAACAgEAAxUAAWr_KfQ0w-CSFseJhXHRmDZIzNXvAAIUDwACZyj4R5iyTb3iuP1LPQQ`
representa a carta indisponível (sticker set `uno_grey_swap_by_unocwbot`, feito
com o PNG em `assets/stickers/swap_hands_grey.png`; o ID herdado do baralho de
referência era rejeitado pelo Telegram com `DOCUMENT_INVALID`). Ela segue o
mesmo fluxo visual das demais cartas cinza, com resultado `grey_` e sem token de
jogada. O sticker colorido continua sendo usado quando a carta é jogável.

Homologação: abrir uma mão com Trocar cartas indisponível (ex: sob +2 ou
coringa no topo) e confirmar que o sticker cinza é renderizado normalmente sem erros.
Depois de desbloquear a carta, conferir o sticker colorido. O fluxo de trocar + verde,
manter + azul, dois jogadores e última carta (término imediato sem escolhas) foi
homologado em 2026-11-19 com a troca do sticker cinza inválido: mãos e turno mudam
apenas na cor, menus antigos são recusados e somente o responsável pela decisão é
mencionado.


> Atualização de 2026-09-23: as regras abaixo descrevem a milestone corretiva.
> O roteiro histórico da M3 mais adiante contém comportamentos já substituídos.

## Recuperação isolada por grupo

O comando `/reset` existe para recuperar um grupo quando uma chamada anterior
ficou lenta, bloqueada ou deixou estado inconsistente. Ele percorre uma fila de
recuperação própria, com dois workers e capacidade limitada, portanto não depende
de espaço na lane normal do chat.

Antes de alterar o estado, o adapter autentica o remetente. O responsável pela
partida ativa pode executar o comando diretamente. Outros usuários precisam ser
confirmados pela API do Telegram como criador ou administrador do grupo. Mensagens
privadas, tópicos de fórum e remetentes anônimos são recusados explicitamente.

Após a autorização, o dispatcher aposenta a lane daquele chat: cancela o
contexto dela e marca suas tarefas enfileiradas para descarte antes da
execução. A próxima tarefa cria uma lane nova e limpa para o grupo,
permitindo `/newgame` imediatamente mesmo se uma tarefa antiga continuar
presa ignorando o cancelamento. O serviço remove a partida ativa, os índices de participantes e todo histórico do
chat; o TokenStore invalida os tokens de cada partida removida. Outros chats não
são interrompidos.

Cada tarefa possui uma barreira de recuperação de panic com log do tipo da tarefa,
chat e stack trace. Payloads, mãos, tokens e segredos não são incluídos nesse log.
Cancelamento cooperativo não encerra à força código externo que ignore `context`,
mas isola esse trabalho da nova geração e impede que ele volte a alterar o estado
removido pelo serviço.

## Encerramento, contexto inline e menções — milestone corretiva

### Encerramento

A engine já produzia `GameFinished` sem `TurnChanged` ao restar um jogador. O
problema relatado como "partida não disponível ou você não participa dela" vinha
do botão `Suas cartas` anexado à confirmação final. Agora os teclados recebem a
view pública e não oferecem ações em `Closed`/`Finished`. Refresh de uma mensagem
encerrada envia teclado vazio explicitamente, removendo botões anteriores.

Botões em mensagens históricas não são editados em massa. Ao abrir um deles,
`ErrGameClosed` produz "Partida encerrada", sem mão ou convite de continuação;
após descarte do resumo, permanece a resposta genérica de indisponibilidade.
Erros de ação consultam a view atual e só oferecem `Suas cartas` se o usuário
continua participante de uma partida aberta. Encerramento natural, cancelamento e
saída terminal invalidam os tokens existentes daquele jogo; ações já consumidas
ou consultas concorrentes continuam sujeitas à validação definitiva do serviço.

O scheduler descobre candidatos sem mutação e executa AutoSkip + mensagem dentro
da fila do chat. Isso impede a publicação tardia de um turno obsoleto após vitória.
O mesmo código é usado por polling e webhook. O aviso de pulo é curto — quem foi
pulado, o tempo restante e `Vez de:` — sem `🃏 Topo:` nem a ordem com contagens,
que pertencem exclusivamente a `/state`. O tick de descoberta acompanha o piso
`MIN_TURN_TIME`, não o timeout cheio, para não perder prazos já degradados.

### O contexto não é mais visível

Na v2, `Suas cartas` usava `switch_inline_query_current_chat` com
`g_<GameID>_<revision>` (37 caracteres) e o identificador aparecia no campo de
texto do chat. Na v3 a query é **vazia**: nada é escrito no campo de texto.

O bot resolve a partida pelo **jogo atual do jogador**, mantido em memória e
atualizado quando o jogador age em um grupo ou joga uma carta. É o mesmo modelo
do bot upstream, que conserva um único jogo corrente por usuário. O seletor de
partidas e o prefixo `g_` foram removidos.

A restrição é técnica: `InlineQuery` não transporta `chat_id`, e
`inline_message_id` não permite recuperar o destino por uma API documentada.
Fontes: [botões](https://core.telegram.org/bots/api#inlinekeyboardbutton),
[InlineQuery](https://core.telegram.org/bots/api#inlinequery),
[ChosenInlineResult](https://core.telegram.org/bots/api#choseninlineresult).

A mão continua exigindo participação validada por `PlayerView`. Tokens de ação
permanecem vinculados a usuário, jogo, chat, ação, carta/cor, revision e TTL;
`ChosenInlineResult` usa o registro do token, não a query recebida, para aplicar
a ação e escolher o grupo de confirmação. Um menu antigo não redireciona uma
decisão para outro grupo.

### Destino dos nomes

Após `GetMe`, o BotID é disponibilizado ao renderer antes da entrada de updates.
`PlayerLink` separa nome exibido de destino e usa a view resultante da ação:

| Estado | Destino |
|---|---|
| Lobby, encerrado, cancelado ou sem contexto | BotID para todos |
| TakingTurn | UserID real só para CurrentTurn; demais apontam ao BotID |
| ChoosingColor | UserID real só para ColorChooserID; demais apontam ao BotID |
| ChoosingPlayer | UserID real só para PlayerChooserID; demais apontam ao BotID |

A regra inclui responsável, colocações, entrada/saída, confirmações, UNO, erros e
timeout. Nomes e usernames exibidos são preservados com escape HTML. Renderer
isolado sem BotID válido produz texto escapado, sem fabricar link com ID zero.
Mensagens históricas não têm seus targets reescritos a cada mudança de turno.

A API suporta `tg://user?id=...` em links HTML e seu objeto `User` inclui bots.
O uso do BotID é fundamentado nesse contrato, com o bot presente no grupo. A
apresentação e abertura do perfil precisam de homologação nos clientes; não há
garantia de comportamento visual idêntico em todos eles. Fontes:
[formatação](https://core.telegram.org/bots/api#formatting-options),
[User](https://core.telegram.org/bots/api#user).

### Homologação manual pendente

Executar com um bot de teste, repetindo em polling e webhook:

1. Dois jogadores: finalizar com carta numérica, Reverse, Skip, +2, Wild e +4,
   nos modos Clássico e Regras da Casa. Conferir efeitos homologados, escolha de cor,
   colocações e ausência de botão/turno posterior. Com stacking terminal não
   exigir compra extra nem permitir rebater.
2. Com TURN_TIMEOUT habilitado, concluir próximo ao vencimento e aguardar:
   nenhuma mensagem de timeout ou "Vez de" pode surgir após a confirmação final.
3. Conferir links em lobby, troca de turno, escolha de cor, UNO e encerramento.
   Testar abertura dos targets em Android, iOS e Desktop; só o responsável atual
   deve apontar ao jogador real nas novas mensagens.
4. Participar de dois grupos, usar query vazia e os botões contextuais; confirmar
   mão e destino corretos. Abrir um botão antigo de jogo encerrado.

Testes automatizados validam payloads, estado, concorrência e ambos os ingressos
com API mockada; não substituem esta homologação visual real.


Este documento descreve a arquitetura, o fluxo de execução, os detalhes de segurança e o roteiro de homologação do adapter Telegram do UnoKamikaze V2.

---

## 1. Visão Geral e Arquitetura

O UnoKamikaze V2 é executado via `./cmd/bot` e consome diretamente a camada de aplicação desacoplada (`internal/game.Service`).

```text
                               +----------------------------------+
                               | Telegram Bot API (Long Polling)  |
                               +-----------------+----------------+
                                                 |
                                                 v
                                    +------------+-----------+
                                    |       Dispatcher       |
                                    +------------+-----------+
                                                 |
                       +-------------------------+-------------------------+
                       |                                                   |
                       v (lane serial por ChatID, sob demanda)          v (paralelo, teto alto)
            +----------+----------+                               +--------+---------+
            |   Lanes por chat    |                               |   Inline paralelo|
            +----------+----------+                               +--------+---------+
                       |                                                   |
       +---------------+---------------+                                   |
       |               |               |                                   |
       v               v               v                                   v
  [Commands]     [Callbacks]     [ChosenResult]                      [InlineQuery]
       |               |               |                                   |
       +---------------+---------------+                                   |
                       |                                                   |
                       v                                                   v
           +-----------+-----------+                           +-----------+-----------+
           |  internal/game.Service|                           |      TokenStore       |
           +-----------+-----------+                           +-----------------------+
                       |                                                   |
                       v                                                   v
           +-----------+-----------+                           +-----------+-----------+
           |   internal/uno Engine |                           | Tokens de Ação/Cursor |
           +-----------------------+                           +-----------------------+
```

### Princípios de Design
1. **Separação estrita**: A engine (`internal/uno`) e o serviço (`internal/game`) não importam pacotes do Telegram nem dependem de detalhes da API externa.
2. **Autor confiável**: O Telegram adapter obtém o ID do usuário de `update.From.ID` e passa para o serviço como `game.Actor`. O usuário nunca pode falsificar sua identidade.
3. **Mão privada via Inline Mode**: Apenas o jogador autenticado vê sua mão através de inline query privada (`@bot`). Nenhuma carta da mão de outros jogadores é enviada ao grupo ou a outros clientes.
4. **Confirmação oficial**: A seleção via inline publica imediatamente o sticker selecionado e dispara o evento `ChosenInlineResult`. O bot consome o token atomicamente, aplica a ação no `Service` e envia a confirmação oficial no grupo cadastrado.

---

## 2. Transporte e Concorrência

- **Biblioteca**: `telego v1.10.0` com long polling, webhook e `net/http`.
- **Long polling**:
  - `GetUpdatesParams` sempre envia `timeout=30` e `limit=100`. Parâmetros não nulos sem `Timeout` fariam o telego enviar `timeout=0` (short polling), aumentando muito o consumo e a exposição a `429`.
  - O cliente HTTP usa timeout de 45s, acima dos 30s do long polling, para dar margem à resposta do Telegram.
  - O telego reaplica long polling a cada 8s após erro de transporte.
  - Em `429`, `getUpdates` respeita integralmente o `retry_after` informado (limitado a 5 minutos) antes de tentar de novo; os demais métodos mantêm no máximo uma repetição curta para não bloquear trabalho visível.
- **Rate limiter de saída**: toda chamada à Bot API passa pelo `SafeAPICaller`, onde os métodos que entregam ou alteram mensagem (`sendMessage`, `sendRichMessage`, `sendPhoto`, `sendSticker`, `editMessageText`, `editMessageReplyMarkup`, `editMessageCaption`, `deleteMessage`, `setMessageReaction`) esperam numa fila FIFO global limitada a `TELEGRAM_SEND_RATE_LIMIT` envios/s (padrão 30, teto do Telegram; burst de 5). A espera conta no timeout da tarefa e cancelamento libera o lugar sem consumir token. `answerInlineQuery`/`answerCallbackQuery` (críticos em latência), leituras `get*` e comandos administrativos ficam fora da fila. Limites por chat (1 msg/s, 20 msg/min em grupo) não são aplicados, como no upstream: o fluxo do jogo edita a mesma mensagem repetidamente e um balde por chat atrasaria a partida.
- **Startup seguro**:
  - `GetMe`: valida nome de usuário e flag `SupportsInlineQueries`. Se o modo inline estiver desabilitado, o bot falha no startup orientando o uso do `/setinline` no @BotFather.
  - `GetWebhookInfo`: em polling, um webhook ativo é removido com `drop_pending_updates=false` antes de iniciar o long polling.
  - `SetMyCommands`: registra menus por escopo. O privado recebe `/start` e
    `/help`; grupos recebem comandos de partida e `/help`; o escopo padrão mantém
    `/help` como fallback.
- **Observabilidade**:
  - Os logs internos do telego são encaminhados ao `slog` com o token redigido.
  - Erros de transporte também são redigidos antes de sair do caller.
  - No webhook, o startup registra `webhook configured` e `webhook status`; um monitor a cada 5 minutos alerta quando houver `pending_update_count` ou erro recente de entrega.
- **Apresentação privada**:
  - `/start` envia boas-vindas com passo a passo, comandos (incluindo
    `/importranking` para administradores), o bloco de regras compartilhado com
    o `/help` e um botão para adicionar o bot a grupos usando
    `https://t.me/<username>?startgroup=true`.
  - O username vem de `GetMe`; não há nome de bot fixo no texto nem no link.
  - O payload de grupo `/start@bot true` confirma a adição e orienta `/newgame` e
    `/help`, sem tentar iniciar uma partida inexistente. `/start` sem payload
    inicia a partida nos grupos.
  - `/help` lista os comandos em blockquote com nomes ingleses e textos em
    português, e registra a origem brasileira baseada no `@unopybot`.
- **Lane serial por ChatID**:
  - Cada chat tem sua própria lane FIFO, criada sob demanda pela primeira tarefa e removida quando fica ociosa; não há partição fixa nem worker compartilhado entre grupos.
  - Garante ordem estrita de execução para a mesma partida, eliminando condições de corrida entre comandos e jogadas, sem um grupo esperar atrás de outro.
  - Chats diferentes executam em paralelo até um teto global generoso de 128 tarefas simultâneas; a vaga só é ocupada quando a tarefa chega à frente da lane, então esperar na fila não consome capacidade. A admissão total é limitada a 8192 tarefas de chat no sistema e a 128 tarefas esperando por chat.
  - Cada tarefa de chat tem timeout de 20s contado do início da execução.
- **Recuperação por ChatID**:
  - `/reset` entra por uma fila independente com 2 workers e capacidade 32.
  - Cada reset aposenta a lane e o contexto do chat; trabalhos antigos enfileirados são descartados e comandos novos seguem por uma lane limpa, sem esperar tarefa antiga presa.
- **Inline**:
  - Consultas inline não têm chat para serializar e respondem em paralelo, até 256 ao mesmo tempo, com admissão total limitada a 1024 e timeout de 10s por consulta (espera e execução); consulta que estoura o prazo esperando vaga é descartada em vez de responder atrasada.
  - Não bloqueiam nem são bloqueadas por requisições de rede no chat de grupo. A jogada escolhida (`ChosenInlineResult`) entra na lane do chat do jogo, como os demais comandos.
- **Backpressure**:
  - Filas limitadas rejeitam trabalho de forma segura sob sobrecarga sem corromper o estado do jogo.
  - Em webhook, a rejeição vira `503` e o Telegram reenvia o update; em polling, a tarefa descartada não é reenviada.
- **Shutdown gracioso**:
  - Intercepta `SIGINT`/`SIGTERM`, interrompe o polling, drena os trabalhos admitidos nas filas em até 10 segundos e encerra as conexões.

---

## 3. Token Store e Anti-Cheat

Para prevenir ataques de repetição, falsificação de jogadas e cache indevido do cliente Telegram:

1. **Tokens de 128 bits**:
   - Gerados a partir de `crypto/rand` e codificados em base64 URL-safe (22 caracteres).
   - Cabem com folga no limite de 64 bytes do `id` de resultados inline do Telegram.
2. **Dois tipos de tokens**:
   - `ActionToken`: vinculado a `(UserID, GameID, ChatID, Action, Revision, TTL)`.
   - `CursorToken`: vinculado a paginação de mãos ou lista de partidas `(UserID, Offset, Revision, TTL)`. Nunca pode ser consumido como ação.
3. **Consumo atômico**:
   - `ConsumeAction(token, actorID)` é uma operação sob mutex. Apenas o primeiro concorrente obtém sucesso (`ConsumeOK`).
   - Tentativas subsequentes recebem `ConsumeAlreadyConsumed` e não reexecutam a ação.
4. **Invalidação**:
   - Cancelamento, encerramento ou saída de jogador invalidam imediatamente todos os tokens pendentes daquela partida/usuário.
5. **Limites e Evicção FIFO**:
   - Limite global interno fixo de 20.000.
   - Limite interno fixo de 512 por usuário.
   - Limpeza oportunista na inserção sem necessidade de timers em background.

---

## 4. Bypassing do omitempty da Telego

Na biblioteca `telego v1.10.0`, o tipo `AnswerInlineQueryParams` possui tags `omitempty` nos campos:
- `cache_time`
- `is_personal`
- `next_offset`

Quando `cache_time` é 0, o encoder padrão omite o campo, fazendo o Telegram adotar o cache default de 300 segundos. Para contornar isso de forma nativa e sem HTTP paralelo:
- Foi criado o `InlineRequestConstructor` implementando `telegoapi.RequestConstructor`.
- Intercepta chamadas de `AnswerInlineQueryParams` e serializa uma struct explícita sem `omitempty`.
- Garante o envio estrito de:
  ```json
  {
    "inline_query_id": "...",
    "results": [...],
    "cache_time": 0,
    "is_personal": true,
    "next_offset": ""
  }
  ```

---

## 5. Roteiro para Aceite Manual no Telegram

> [!IMPORTANT]
> **Critério de conclusão**: Este aceite deve ser executado manualmente em ambiente real com Telegram antes de declarar a homologação final.

### Pré-requisitos
1. Obter um bot token com o [@BotFather](https://t.me/BotFather).
2. Habilitar o modo inline: `/setinline` -> escolher o bot -> definir placeholder (ex: `Suas cartas de UNO`).
3. Habilitar o feedback inline em 100%: `/setinlinefeedback` -> escolher o bot -> selecionar `Enabled (100%)`.
4. Criar dois grupos no Telegram (Grupo A e Grupo B) e adicionar o bot como administrador/membro com permissão para enviar mensagens.

### Passos do Teste

1. **Inicialização do Bot**:
   ```bash
   cp .env.example .env
   # Preencher TOKEN=.env com o token real
   go run ./cmd/bot
   ```
   Verificar no log: `connected to telegram bot`, `started long polling updates`.

2. **Lobby e Inscrição (Grupo A)**:
   - Jogador 1 (Owner) digita: `/newgame`
     - Verificar: O bot responde com a mensagem de lobby, indicando Jogador 1 como responsável e 0 jogadores inscritos.
   - Jogador 2 digita: `/join`
     - Verificar: O bot atualiza o lobby com 1/10 jogadores inscritos.
   - Jogador 3 digita: `/join`
     - Verificar: O bot atualiza o lobby com 2/10 jogadores inscritos.
   - Um espectador (não inscrito) tenta `/start`
     - Verificar: O bot recusa informando que apenas jogadores inscritos podem iniciar.
   - Jogador 2 digita: `/start` (qualquer inscrito pode iniciar, mesmo sem o responsável)
     - Verificar: O bot anuncia o início da partida, exibe a carta do topo, o jogador da vez e anexa os botões `🃏 Suas cartas` e `🔄 Atualizar estado`.

3. **Fluxo de Jogada via Inline**:
   - O jogador da vez clica no botão `🃏 Suas cartas` (ou digita `@usernamebot` no chat):
     - Verificar: Abre o menu inline com:
       1. Artigo de cabeçalho com informações da mesa.
       2. Botão de comprar (se ainda não comprou) ou passar (se já comprou).
       3. Cartas da mão: cartas jogáveis com stickers normais e coloridos; cartas não jogáveis com stickers cinzas.
   - O jogador clica em uma carta jogável:
     - O sticker é enviado no grupo com o teclado inline `⏳ Aguardando validação`.
     - Quase instantaneamente, o teclado do sticker é atualizado para `✅ Confirmado`.
     - O bot envia a confirmação oficial no grupo: quem jogou a carta, a nova carta do topo e quem é o próximo jogador.

4. **Cartas Especiais e Escolha de Cor**:
   - Jogar um Wild (Coringa) ou +4:
     - O bot entra na fase `ChoosingColor` e anuncia no grupo que o jogador deve escolher a cor.
     - O jogador abre `@usernamebot`: o menu inline exibe os 4 botões de cores (Vermelho, Azul, Verde, Amarelo).
     - O jogador seleciona uma cor.
     - O bot confirma a cor escolhida e passa a vez aplicando as penalidades devidas (+4 faz o próximo comprar 4 e perder a vez).

5. **Teste de Rejeição de Stale (Anti-Cheat)**:
   - Jogador abre o menu `@usernamebot`.
   - Outro jogador realiza uma jogada ou entra na partida, alterando a `Revision`.
   - O jogador tenta clicar no resultado que estava aberto anteriormente:
     - Verificar: O bot recusa a jogada informando "Seleção antiga: a partida mudou. Abra Suas cartas novamente.", sem alterar o estado do jogo.

6. **Multi-grupo**:
   - No Grupo B, criar outra partida com `/newgame`.
   - Um participante do Grupo A que também está no Grupo B digita apenas `@usernamebot` (sem `g_<id>`):
     - Verificar: O bot lista os dois grupos disponíveis para o jogador escolher qual mão abrir.

7. **Encerramento da Partida**:
   - Continuar a partida até um jogador bater (zero cartas).
   - Sob `BotRules`, o jogador obtém a 1ª colocação e a partida continua para os demais decidirem as próximas colocações até o encerramento total (`GameFinished`).

## Transporte Webhook e Operação em Produção

O transporte padrão é o long polling (`TELEGRAM_MODE=polling`). Para produção atrás de HTTPS e reverse proxy, o webhook é o transporte recomendado: ele elimina o ciclo de `getUpdates`, não sofre `429` de long polling e permite que o Telegram reenvie updates quando o endpoint responde `5xx`/`503`.

Para receber updates por webhook, configure `TELEGRAM_MODE=webhook` e uma `WEBHOOK_URL` pública HTTPS com caminho dedicado, por exemplo `https://bot.exemplo.com/telegram`. O servidor compartilhado atende em `WEB_ADDR` (padrão `:8080`); a terminação TLS fica no reverse proxy ou plataforma externa. A URL pública não pode ser deduzida do endereço local. O segredo é derivado internamente com HMAC-SHA256, master `MINIAPP_SECRET` decodificado e contexto exclusivo `unokamikaze/v2/telegram-webhook-secret/v1`. A saída em Base64URL sem padding tem 43 caracteres compatíveis com `secret_token`; não é a chave AES original. O header `X-Telegram-Bot-Api-Secret-Token` é validado em tempo constante e o segredo nunca é registrado.

No modo webhook o bot aplica `setWebhook` em todo startup, inclusive quando a URL não mudou, para garantir que alterações do segredo sejam efetivadas. Falhas transitórias são repetidas até três vezes com backoff curto. `drop_pending_updates` é sempre `false` (política interna fixa). Ao voltar para polling, um webhook existente é removido com `drop_pending_updates=false`, preservando updates pendentes. O shutdown normal não remove o webhook remoto.

### Requisito de instância única

O estado das partidas vive em memória. Vários grupos e partidas simultâneas funcionam no mesmo processo, mas **duas instâncias do bot não são suportadas**:

- Em polling, dois containers com o mesmo token recebem `409 Conflict` do Telegram.
- Em webhook, o proxy pode distribuir updates entre containers diferentes, dividindo o estado das partidas.
- O Coolify faz rolling update por padrão e inicia o container novo antes de parar o antigo. Configure **Container naming = Consistent name (no rolling updates)** ou use um deploy Docker Compose, que para o container antigo antes de iniciar o novo.

Mantenha uma única instância e nenhum processo local/remoto usando o mesmo token. Qualquer deploy reinicia o processo e perde partidas em andamento; isso é uma limitação separada do transporte.

### Verificação operacional

- O startup registra `webhook configured` com URL sanitizada e `webhook status` com `pending_update_count` e último erro de entrega.
- Um monitor a cada 5 minutos alerta quando houver updates pendentes ou erro recente.
- `GET /healthz` retorna `200 OK` para liveness; `/readyz` só fica pronto depois do registro do webhook.
- O endpoint de webhook aceita somente `POST` JSON no caminho configurado, com corpo limitado a 1 MiB, e retorna `503` quando a fila está cheia para o Telegram reenviar.
- Updates repetidos são ignorados por uma deduplicação em memória; após reinício essa proteção é perdida.
- Valide com `getWebhookInfo` após o deploy e teste comandos, inline e callbacks. Se o proxy não encaminhar `X-Telegram-Bot-Api-Secret-Token` ou o POST, o bot ficará sem updates mesmo com o processo saudável.

## Endereçamento de comandos em grupos

Comandos em grupos e supergrupos exigem `@username` do bot, com comparação sem distinção de maiúsculas/minúsculas. Os nomes são **sempre ingleses** em todos os grupos (`/join@SeuBot`, `/newgame@SeuBot`…); as grafias portuguesas antigas são ignoradas. `/reset` também exige destinatário antes de entrar na recovery lane. Comandos sem sufixo ou dirigidos a outro bot são ignorados; callbacks e consultas inline mantêm seu fluxo. No privado, comandos sem sufixo continuam aceitos, também em inglês. As descrições do menu e todas as mensagens permanecem em português.

Novas configurações de grupo passaram a usar ranking Colocação (valor interno `updated`). A migration 0008 alterou somente o DEFAULT SQL, sem converter grupos existentes nem alterar pontos.
