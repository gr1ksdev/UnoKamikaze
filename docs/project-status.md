# UnoKamikaze — Estado do projeto

Revisão: **2026-12-29**. Produção é a branch `main`; o desenvolvimento
acontece na `dev`. A antiga branch `v3` não existe mais — "v3" abaixo é o
nome histórico da linha de produto (bot de Telegram puro), não uma branch.
O workflow único `container.yml` publica `:lts`/`:latest` a partir da
`main` e `:beta` a partir da `dev` (ver `docs/branching.md`).

Na `dev`, ainda não promovidos à `main`: lane FIFO por chat, carta de
trocar de mão configurável (global/grupo, `/swap` do dono, migration 0018),
rate limiter global de envios, narrador que chama decisões pelo nome,
lobby enxuto, `/start` por jogador inscrito, pacote de fluidez (batch de
resultados, caches com TTL, pool explícito, grito de UNO sem reação),
logs de diagnóstico do inline, ranking de grupo em tabela rica
(`/ranking` e fim de partida) e porta de entrada multilíngue: `/start`
privado rico com foto e botões (ajuda, comandos, idioma — sem comando
de idioma; painéis ricos editam a própria mensagem), textos de entrada
e `/ranking` (com as estatísticas do mês recolhidas abaixo da tabela;
`/stats` virou apelido silencioso, fora dos menus) em inglês/português/espanhol/russo pelo idioma do
usuário (inglês é o padrão; detecção pelo Telegram a cada mensagem, só
a escolha manual pelo botão é salva, migration 0019;
a detecção automática é o padrão escondido, sem botão) e menus de comandos por idioma.
Mensagens do jogo também traduzidas nos 4 idiomas (fase B, 2026-12-29).

---

## 1. O que é a v3

Um **bot de Telegram puro**. A v3 remove a Mini App, a API REST e o WebSocket
do produto v2. Não há frontend, não há endpoints, não há segunda interface.

| Antes (v2) | Agora (v3) |
|---|---|
| Mini App React/PixiJS (`web/`, 4.221 linhas TS) | removido |
| API REST + WebSocket (`internal/httpapi`, 1.432 linhas) | removido |
| Cache de avatares (`internal/media`) | removido |
| Import de ranking legado (`internal/rankingimport`) | removido |
| Ranking global, perfil e salas livres | removidos |
| Dois modos (Clássico e Regras da Casa) | **um modo: Regras da Casa** |
| `/play`, `/privacidade`, `/dar` | removidos |
| `g_<GameID>_<revision>` visível no campo de texto | **nada visível** |
| Estado detalhado em toda mensagem | só a ação e `Vez de: Fulano` |

Ganhos mensuráveis: **~5.000 linhas Go + 4.221 linhas TS + 2 MB de assets**
removidos, e a imagem Docker deixou de ter runtime Node.

---

## 2. Matriz de maturidade

| Área | Status | Testado | Homologado | Observação |
|---|---|---|---|---|
| Engine (`internal/uno`) | IMPLEMENTED + HOMOLOGATED | regras, invariantes, lifecycle | interno e Telegram real | copy-on-write, revisão estrita |
| Aplicação (`internal/game`) | IMPLEMENTED + HOMOLOGATED | autorização, views, concorrência | interno e Telegram real | isolamento por partida |
| Adapter Telegram | IMPLEMENTED + HOMOLOGATED | handlers, comandos, callbacks | Telegram real | tokens de uso único |
| Regras da Casa | IMPLEMENTED + HOMOLOGATED | engine, serviço, inline, renderer | Telegram real | único modo agora |
| Ranking Vitória/Colocação | IMPLEMENTED; N=1 PENDENTE DE HOMOLOGAÇÃO | cálculo, elegibilidade, monthly | Telegram real (N≥2) | política `completed-placements-v1`; N=1 agora pontua |
| `/skip` | IMPLEMENTED + HOMOLOGATED | engine, serviço, comando | Telegram real | em uso |
| `/kick` | IMPLEMENTED + HOMOLOGATED | engine, serviço, comando | Telegram real | em uso |
| `/ranking` + estatísticas | IMPLEMENTED | tabela rica, bloco recolhível, card em código, cache file_id | pendente Telegram real | `/stats` é apelido silencioso |
| Troca de mãos manual + bloqueio com 🚫 | IMPLEMENTED + HOMOLOGATED | engine, serviço, inline, renderer | Telegram real | vítima entrega a mão ou bloqueia; timeout troca |
| Webhook | IMPLEMENTED + HOMOLOGATED | HTTP, secret, retry, status, dedupe | produção real | transporte de produção |
| Polling | IMPLEMENTED + HOMOLOGATED | transporte com mocks | Telegram real | `timeout=30` |
| Docker | IMPLEMENTED + HOMOLOGATED | build no CI | produção real | multi-arch sem Node |
| GHCR | IMPLEMENTED + HOMOLOGATED | workflow `container.yml` | publicação confirmada | `main`: `:lts`/`:latest`; `dev`: `:beta`; ambas `sha-<commit>` |
| Recuperação / reset | IMPLEMENTED + HOMOLOGATED | autorização, isolamento, filas | Telegram real | lane nova por chat |
| Privacidade da mão | IMPLEMENTED + HOMOLOGATED | views, tokens | Telegram real | `PlayerView` só do solicitante |
| Política de menções | IMPLEMENTED | renderer | aceitação visual pendente | BotID por padrão |

---

## 3. Garantias que a v3 preserva

1. **Anti-cheat**: token de 128 bits, consumo atômico, revisão na engine.
2. **Privacidade das mãos**: `PlayerView` devolve só a mão do solicitante.
3. **Política de menções**: BotID por padrão; UserID real só para quem tem a
   decisão em mãos.
4. **Atomicidade**: cópia-on-write + `Validate()` + commit tardio.
5. **Idempotência**: `payload_hash` no Postgres + recibos em RAM.
6. **Migrations**: advisory lock transacional, checksum, fail-closed.
7. **Webhook**: segredo derivado, `drop_pending_updates=false`, 503 no
   backpressure, `/healthz` e `/readyz`.
8. **Concorrência**: ordem de lock `entry.mu → indexMu`; zero I/O sob lock.

---

## 4. Decisões de produto da v3

### Modo único

As Regras da Casa são o único modo. O grupo não guarda mais o modo padrão e `/newgame`
ignora seus argumentos. A engine continua genérica — `ClassicRules()` e
`BotRules()` existem para os testes. "Regras da Casa" é só o nome visível ao
jogador (boas-vindas, ajuda, settings); por dentro o identificador continua
`CaseiroRules()` e o valor salvo `caseiro`, sem migration de renomeação.

### Saída do grupo apaga os dados do grupo

Quando o bot é removido ou banido de um grupo, tudo que é do grupo é apagado:
configuração, rankings do grupo (geral e mensal), partidas concluídas naquele
grupo, imports de ranking, linhas de duelo do grupo, diretório de usuários do
grupo e a partida em andamento (descartada sem gravar resultado). O histórico
global do jogador (`player_individual_stats`, `x1_duel_stats`) é preservado.
Rebaixamento de admin não apaga nada. Grupo que vira supergrupo não apaga:
config, rankings e partida ativa migram para o novo `chat_id`. Se o bot
voltar ao grupo, ele recomeça limpo e manda as boas-vindas de novo.

### Comandos em inglês, textos em português

Os nomes dos comandos são **sempre ingleses** em grupos e no privado
(`/newgame`, `/join`, `/settings`, `/help`…). As mensagens, ajuda e descrições do
menu continuam em português. O menu do Telegram é registrado nos escopos
default, privado e grupo, sem override por chat. A migration 0015 normalizou
`group_configs.command_language` para `en`; a coluna permanece apenas por
compatibilidade de schema.

### Sem identificador no campo de texto

O botão **🃏 Suas cartas** abre o menu inline com uma query vazia. O bot
resolve a partida pelo **jogo atual do jogador**, rastreado quando ele age em
um grupo ou joga uma carta. É o mesmo modelo do bot upstream, que mantém um
único jogo corrente por jogador.

Consequência: o seletor de partidas e o prefixo `g_` sumiram. O token de
ação continua amarrando cada jogada ao usuário, à partida, ao chat, à ação e
à revisão.

### Troca de mãos com decisão da vítima

Ao jogar a 🔀 e escolher vítima e cor, a partida entra na fase `BlockingSwap`.
A vítima decide no menu privado: `PassHand` entrega suas cartas, `BlockSwap`
gasta o 🚫 da cor escolhida e cancela a troca (com perda da próxima vez).
A janela abre sempre, tenha ou não a vítima o 🚫. O timeout (`AllowSwap`)
também completa a troca, para ninguém ficar preso. O narrador chama cada
decisão pelo nome (escolha do alvo, escolha da cor e a vítima na janela),
sem linha de vez redundante; a janela não publica carta nem cor do 🚫.

### Card de estatísticas

O `/ranking` mostra a tabela do mês e, recolhidas abaixo dela, as
estatísticas de quem chamou (no fim da partida, as do vencedor) num card
desenhado em código no estilo mesa verde aprovado em 2026-12-29: 7 caixas
por modo (Colocação: pontos/mês, partidas, vitórias, pontos por partida,
posição média, sequência atual, último lugar; Vitória troca pontos por
partida/posição média por não-último % e melhor sequência). Sequência é
partidas seguidas sem ficar em último, nos dois modos. Tudo sai do
histórico gravado (posição, participantes, pontos por partida); imports
legados não têm posição por partida e ficam fora do card mensal. O cache
por `file_id` evita renderização e upload repetidos; `/stats` responde o
mesmo que `/ranking`, sem aparecer nos menus.

### Mensagens

O fluxo anuncia a ação e o próximo turno. O estado detalhado — topo, cor,
classificação e ordem — fica no `/state`.

### Privacidade e ranking global

`/privacidade` e a coluna `ranking_private` saíram: só afetavam o ranking
global da Mini App. O ranking do Telegram mostra os nomes normalmente.

---

## 5. Riscos conhecidos

| # | Risco | Mitigação |
|---|---|---|
| 1 | Pacotes da `dev` aguardam promoção à `main` (migration 0018 aplica na subida) | merge como evento, com backup do banco antes |
| 2 | AGPL-3.0 sem decisão explícita de licença | `LICENSE` adicionado; revisar antes do publish |
| 3 | Estado das partidas em memória | documentado; resultados e ranking no Postgres |
| 4 | Webhook e caches em memória assumem instância única | rodar uma réplica só; revisar caches antes de escalar |
| 5 | Multi-grupo: o menu inline mostra o jogo corrente | `/join` e jogar uma carta atualizam o jogo corrente |
| 6 | Carga em muitos grupos nunca foi caracterizada | limitação conhecida |

---

## 6. Base de validação

```
go build ./...
go vet ./...
go test ./...
go test -race ./...
go vet -tags integration ./...
git diff --check
```

A integração com PostgreSQL exige `-tags integration` e `TEST_DATABASE_URL`;
a migration `0013_v3_cleanup` remove `ranking_private`,
`user_privacy_settings` e `default_game_mode`.
