# Uno

Bot de UNO para jogar em grupos do Telegram. As cartas são jogadas por
stickers, a mão de cada jogador fica privada (inline) e o grupo acompanha a
partida pelo chat. Tem ranking mensal por grupo com card de estatísticas,
duelos 1x1, Regras da Casa e a carta 🔀 de trocar de mão, que pode ser
ligada ou desligada em cada grupo.

O bot fala inglês, português, espanhol e russo: segue o idioma do seu
Telegram e dá para trocar pelo botão no privado.

## Ranking

Cada grupo escolhe o sistema de pontos no `/settings`:

- **Colocação** (padrão): os pontos seguem a posição final — o vencedor
  ganha 5, o último ganha 0 e o meio segue uma escada.
- **Vitória**: quem não fica em último ganha +1 ponto.

O `/ranking` mostra a tabela do mês com medalhas nos três primeiros, a sua
linha em destaque e um card com as suas estatísticas. Duelos 1x1 têm placar
próprio, fora do ranking mensal.

## Comandos

No grupo, mencione o bot: `/newgame@SeuBot`. No privado, não precisa.

| Comando | O que faz |
|---|---|
| `/newgame` | Cria uma partida |
| `/join` | Entra na partida |
| `/start` | Inicia a partida; no privado, apresenta o bot (como jogar, comandos e idioma) |
| `/leave` | Sai da partida |
| `/close` · `/open` | Fecha ou abre a entrada de novos jogadores |
| `/kill` | Cancela a partida |
| `/skip` | Pula o turno de quem está demorando |
| `/kick` | Expulsa um jogador (responda à mensagem dele) |
| `/state` | Mostra como está a partida |
| `/ranking` | Ranking mensal do grupo com seu card de estatísticas; no privado, os seus rankings |
| `/settings` | Configura o ranking e a carta 🔀 do grupo |
| `/importranking` | Importa um ranking antigo para o grupo |
| `/reset` | Limpa partida travada ou inacabada |
| `/x1new` | Abre um duelo 1x1 no grupo |
| `/x1history` | Seu histórico de duelos |
| `/help` | Lista os comandos e instruções |
| `/swap` | Liga ou desliga a carta 🔀 em todos os grupos (só o dono, no privado) |

`/stats` também funciona, como apelido do `/ranking`.

Para jogar as cartas, toque em **🃏 Suas cartas** no chat: sua mão aparece
só para você, com as cartas jogáveis coloridas e as demais em cinza.

## Tecnologias

- Go
- PostgreSQL
- Docker

## Como deixar online

Você precisa de um token de bot (criado no @BotFather) e de um PostgreSQL.

### Do jeito mais simples

```bash
cp .env.example .env
# Preencha TOKEN e DATABASE_URL no .env
docker compose up -d   # sobe o PostgreSQL local
go run ./cmd/bot
```

Pronto: o bot já está online. As tabelas do banco são criadas
automaticamente na primeira execução.

### Em produção

Use a imagem pronta publicada pelo projeto. A branch `main` é a produção
(tags `:latest` e `:lts`); a `dev` publica a `:beta` para testes.

```bash
docker run -d --name uno --env-file .env \
  ghcr.io/gr1ksdev/unokamikaze:latest
```

No `.env`, além de `TOKEN` e `DATABASE_URL`, configure o modo de produção:

```env
TELEGRAM_MODE=webhook
SECRET_KEY=          # gere com: openssl rand -base64 32
WEBHOOK_URL=https://bot.exemplo.com/telegram
```

O endereço do `WEBHOOK_URL` precisa ser público, com HTTPS, e apontar para
a porta do bot (`8080` por padrão). Rode uma única instância: as partidas
em andamento ficam na memória e um reinício as encerra, mas rankings e
resultados permanecem salvos no banco.

As migrations do banco rodam automaticamente na subida de uma imagem nova —
faça backup do banco antes de atualizar.
