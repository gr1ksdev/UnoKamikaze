# UnoKamikaze

Bot de UNO em Go para o Telegram, em modo inline, com stickers para jogar as
cartas.

---

## O que é a v3

A v3 é um **bot de Telegram puro**. Sem Mini App, sem API REST, sem WebSocket:
tudo acontece dentro do Telegram, com a mão privada no menu inline e o estado
público no chat do grupo.

- **Um único modo de jogo — Regras da Casa.** A carta 🔀 Trocar cartas faz parte do
  baralho (109 cartas) e pode ser desligada por grupo ou globalmente
  (108 cartas). Não há escolha de modo.
- **Ranking que conta colocação e pontos.** Duas políticas de pontuação
  (`Vitória` e `Colocação`) e um ranking mensal por grupo, com desempate por
  melhor colocação, conclusão mais recente e UserID.
- **Webhook como transporte de produção.** Long polling é o padrão local.
- **Mensagens enxutas.** O fluxo anuncia a jogada e o próximo turno
  (`Vez de: Fulano`). O estado detalhado fica no `/state`.

O projeto descende do bot [@unobot](https://github.com/jh0ker/mau_mau_bot)
(AGPL-3.0), cujo baralho de stickers é preservado aqui.

---

## Executando

```bash
cp .env.example .env
# Configure TOKEN, DATABASE_URL e MINIAPP_SECRET no .env
go run ./cmd/bot
```

Ou via Docker:

```bash
docker build -f Dockerfile.v2 -t unokamikaze:v3 .
docker run --rm -p 8080:8080 --env-file .env unokamikaze:v3
```

As migrações do PostgreSQL são verificadas e aplicadas automaticamente na
inicialização, com advisory lock transacional fail-closed.

### Variáveis de ambiente

| Variável | Finalidade / padrão |
|---|---|
| `TOKEN` | Token obrigatório do bot Telegram |
| `DATABASE_URL` | Conexão PostgreSQL obrigatória |
| `TELEGRAM_MODE` | `polling` (padrão) ou `webhook` |
| `TURN_TIMEOUT` | Tempo inicial de cada turno; padrão `2m` |
| `SKIP_TIME_PENALTY` | Tempo perdido pelo jogador a cada pulo; padrão `20s` |
| `MIN_TURN_TIME` | Piso do cronômetro (automático e `/skip`); padrão `15s` |
| `WEB_ADDR` | Endereço HTTP das sondas e do webhook; padrão `:8080` |
| `OWNER_ID` | Opcional: ID numérico do dono; habilita o `/swap` no privado |
| `TELEGRAM_SEND_RATE_LIMIT` | Teto global de envios de mensagem/s; padrão `30` (limite do Telegram), excedente espera na fila |
| `MINIAPP_SECRET` | Exatamente 32 bytes em Base64; gere com `openssl rand -base64 32` |
| `WEBHOOK_URL` | Somente no modo webhook: URL pública HTTPS com caminho dedicado |

Políticas internas fixas: logs `info`, histórico de 100 partidas encerradas,
tokens inline com TTL `2m`, limite global de 20.000 e por usuário de 512,
timeout das migrations de `2m` e descarte de updates pendentes desativado.

---

## Comandos

Os **nomes dos comandos são sempre em inglês**, em todos os grupos e no
privado. Todos os textos e mensagens do bot continuam em português. O menu e a
sugestão do Telegram (ao digitar `/`) usam os nomes abaixo, com descrições em
português.

| Comando | Descrição |
|---|---|
| `/start` | Apresentação no privado / deep link; inicia a partida no grupo |
| `/help` | Lista de comandos e instruções |
| `/newgame` | Cria uma partida no grupo (você é o responsável) |
| `/join` | Entra na partida aberta ou em andamento |
| `/close` · `/open` | Controla novas entradas (responsável) |
| `/state` | Mostra o lobby ou o estado detalhado da partida |
| `/ranking` | Ranking mensal do grupo; no privado, seus rankings |
| `/stats` | Card em foto com partidas e vitórias; pontos e colocação na legenda |
| `/leave` | Sai da partida em andamento |
| `/skip` | Qualquer participante pode pedir; terceiros só após o prazo do jogador da vez |
| `/kick` | Expulsa um jogador; responda à mensagem dele |
| `/kill` | Cancela a partida (responsável, criador ou admin) |
| `/settings` | Configura ranking e a carta 🔀 do grupo |
| `/swap` | Só o dono (`OWNER_ID`), no privado: padrão global da carta 🔀 |
| `/importranking` | Importa um ranking mensal de uma lista antiga para o grupo (admin; pede confirmação) |
| `/reset` | Recupera o grupo e limpa partida e histórico |
| `/x1new` | Abre um duelo 1x1 no grupo (entrada e início por botões) |
| `/x1history` | Seu histórico global de duelos |

Em grupos e supergrupos, todo comando precisa mencionar o bot:
`/newgame@SeuBot`. No privado, o sufixo é opcional.

### Como jogar as cartas

O jogo acontece no **menu inline**: toque em **🃏 Suas cartas** no chat ou
digite `@SeuBot`. Sua mão privada aparece com as cartas jogáveis coloridas e
as indisponíveis em cinza. Toque numa carta colorida para jogá-la — não há
nenhum identificador no campo de texto.

A cada jogada, o grupo recebe **uma** mensagem: `Vez de: Fulano`. O sticker
publicado pelo inline já mostra a carta. O aviso de UNO e a confirmação final
com as colocações continuam. O estado detalhado fica no `/state`.

### 🔀 Trocar cartas e bloqueio

A carta **🔀 Trocar cartas** abre uma escolha de vítima e o narrador chama
cada decisão pelo nome: `🔀 Fulano, escolha com quem trocar (ou mantenha a
mão):`, depois `🎨 Fulano, escolha uma cor:` e, após a cor,
`🔀 Ciclano, entregue sua mão ou bloqueie a troca:`. A **vítima decide no
menu privado**:

- **➡️ Passar minha mão** — entrega as próprias cartas; o grupo anuncia quem
  passou e as mãos são trocadas.
- **🚫 Pular da cor escolhida** — se a vítima tiver essa carta, ela pode
  bloquear: a troca é cancelada, o 🚫 vai para o descarte e a vítima perde a
  próxima vez em que a vez chegaria nela.
- As demais cartas da mão aparecem em cinza (não acionáveis).

Se a vítima não decidir, a troca acontece automaticamente ao fim do prazo.

A carta pode ser **desligada**: no `/settings` do grupo (administradores ou
quem adicionou o bot) ela fica em **Herdar** (padrão), **Ligada** ou
**Desligada**; o padrão global é controlado pelo dono do bot com `/swap` no
privado (requer `OWNER_ID` no `.env`; sem ele, o comando não responde a
ninguém). Grupo com escolha explícita foge do global. A mudança vale da
**próxima partida** em diante — partida em andamento não muda — e o duelo
1x1 segue a configuração do grupo onde acontece.
A janela de decisão é silenciosa quanto às cartas da vítima: o grupo nunca é
informado sobre quais cartas ela tem, e a janela abre tenha ou não a vítima o
🚫 da cor. Nenhuma mensagem da janela cita a carta de bloqueio nem a cor dela;
o 🚫 só aparece quando a vítima decide jogá-lo.

### Card de estatísticas

`/stats` responde ao comando com `⏳ Gerando seu card...`, removida quando o
card (ou o texto de fallback) é entregue. O card também responde ao comando e
é reaproveitado por `file_id` enquanto os dados não mudam.

---

## Duelos 1x1 (`x1`)

`/x1new@SeuBot` abre um desafio no grupo com o lobby vazio: os dois jogadores
entram pelo botão **Entrar**; com dois inscritos, qualquer membro do grupo pode
apertar **Jogar**. A partida usa as mesmas Regras da Casa e o mesmo
menu inline das partidas normais.

O vencedor recebe **1 ponto** no duelo e o perdedor nenhum. Esse placar é
**global por jogador**: duelos em grupos diferentes somam no mesmo confronto
direto, sem alterar o ranking mensal. `/x1history` mostra o histórico, e o fim
de cada duelo publica o placar atualizado. Um jogador só pode ter um duelo (ou
partida) ativo por vez; desafios sem adversário expiram em 2 minutos.

---

## Ranking e pontuação

| Política | Fórmula | Exemplo com 3 jogadores |
|---|---|---|
| `Vitória` | +1 ponto para todo elegível, menos o último | 1º e 2º: `+1 pt` |
| `Colocação` | `1000 × (N − posição) / (N − 1)`, arredondado | 1º: `+10,00`, 2º: `+5,00`, 3º: `+0,00` |

A pontuação é inteira em centésimos — nunca ponto flutuante.

**Elegibilidade:** só pontuam quem concluiu a partida com colocação válida.
Quem abandona recebe zero pontos e fica fora do ranking, exibido como
`Nome · fora do ranking`. Se a partida termina com um único jogador elegível
(ex: o outro saiu), ele recebe a pontuação máxima — `+10,00` na Colocação ou
`+1 pt` na Vitória. O resultado informa `Motivo: desistência de jogadores.`.

O ranking mensal usa o calendário de `America/Sao_Paulo` e desempata por
melhor colocação na última partida elegível do mês, depois pela conclusão mais
recente e, por estabilidade, pelo UserID.

`/settings` (administradores ou quem adicionou o bot) alterna a política de
ranking do grupo e a carta 🔀 (herdar do global, ligada ou desligada). A troca de sistema de ranking é recusada quando o grupo já
tem pontuações no sistema anterior.

---

## Operação

### Webhook

O webhook elimina o ciclo de `getUpdates`, não sofre `429` e permite que o
Telegram reenvie updates quando o endpoint responde `5xx`. Configure
`TELEGRAM_MODE=webhook` e `WEBHOOK_URL=https://bot.exemplo.com/telegram` e
publique esse caminho pelo proxy até o servidor (`WEB_ADDR`, padrão `:8080`).

O segredo é derivado internamente por HMAC-SHA256 do `MINIAPP_SECRET` com o
contexto `unokamikaze/v2/telegram-webhook-secret/v1`; o segredo mestre nunca é
enviado ao Telegram. `drop_pending_updates` é sempre `false`.

As sondas `GET /healthz` e `GET /readyz` respondem na mesma porta.

### Instância única

O estado das partidas vive em memória: rode **uma única instância**. No
Coolify, configure o container com nome consistente ou sem rolling update,
para que o container antigo seja parado antes do novo. Em polling, duas
instâncias recebem `409 Conflict`; em webhook, o proxy pode dividir os
updates entre elas.

Qualquer reinício perde as partidas em andamento. Os resultados e o ranking
permanecem no PostgreSQL.

### Migrations

Versionadas e embutidas no binário. O ledger e os checksums SHA-256 são
verificados antes de qualquer SQL; versões desconhecidas ou checksums
divergentes impedem o startup, sem corrigir o ledger nem executar downgrade.
Não há comando manual de migration.

---

## Desenvolvimento

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

Testes de integração com PostgreSQL real usam uma base e schemas isolados:

```bash
TEST_DATABASE_URL='postgres://postgres:senha@localhost:5432/unokamikaze_test?sslmode=disable' \
  go test -race -tags integration ./internal/storage/postgres/...
```

### Comando de depuração `/dar`

Para testes locais é possível entregar cartas sem ficar comprando. O comando
**só existe em builds com a tag `debugcards`** e exige administrador do grupo:

```bash
go run -tags debugcards ./cmd/bot
```

No grupo:

```
/dar +4                       # coringa +4 para você
/dar coringa                  # coringa sem cor
/dar troca                    # carta 🔀 Trocar cartas
/dar vermelho 7               # carta numerada
/dar azul +2                  # +2, pular, inverter...
/dar verde 3                  # respondendo a uma mensagem: entrega ao autor
```

Sem responder a uma mensagem, a carta vai para quem digitou. O comando não
aparece no menu do Telegram nem na ajuda, e o binário normal não o contém.
A carta é removida do monte (ou do descarte abaixo do topo) — nunca é criada —,
o inventário é preservado e cada entrega avança uma revisão.

---

## Arquitetura

```
cmd/bot → internal/app (migrations + bot)
              │
     internal/telegram (adapter: filas, tokens, inline, renderer, webhook)
              │
        internal/game (autorização, views, locking, lifecycle)
              │
         internal/uno (engine: regras, atomicidade, revisão)
              │
     internal/storage/postgres ← internal/ranking, internal/groups
```

- A **engine** (`internal/uno`) não conhece Telegram, SQL nem rede. Toda
  ação exige a revisão esperada, é atômica e falha sem alterar o estado.
- A **camada de aplicação** (`internal/game`) autoriza os atores, isola as
  partidas por chat e separa a visão pública da privada: `PlayerView` nunca
  devolve a mão de outro jogador, nem ao responsável.
- O **adapter** (`internal/telegram`) serializa as jogadas por chat, protege o
  inline com tokens de uso único de 128 bits e aplica a política de menções
  (só quem tem a decisão em mãos é citado diretamente).

Detalhes em [docs/](docs/).

---

## Documentação técnica

- [Estado do projeto](docs/project-status.md)
- [Regras da engine](docs/v2-rules.md)
- [Camada de aplicação](docs/v2-application.md)
- [Adapter Telegram e roteiro de aceite](docs/v2-telegram.md)
- [Persistência, configuração e ranking](docs/m7-persistence.md)
- [Branches e publicação](docs/branching.md)
- [Build e distribuição](docs/build.md)
