# Branches e publicação

Repositório: `git@github.com:gr1ksdev/UnoKamikaze.git` (GitHub:
`gr1ksdev/UnoKamikaze`). Módulo Go: `github.com/gr1ksdev/UnoKamikaze`.

A linha de produto é a `v3` (bot de Telegram puro, sem Mini App, API REST ou
WebSocket). Ela vive na branch `main` deste repositório.

## Branches

| Branch | Conteúdo |
|---|---|
| `main` | Produção. Branch padrão. Publica `:lts` e `:latest`. |
| `dev` | Desenvolvimento. Publica `:beta`. |

## Fluxo

1. Desenvolva e faça commits na `dev`.
2. Abra PR da `dev` pra `main` pra promover. Não faça merge das linhas do v2
   na `main`: a árvore do produto não deve receber artefatos da Mini App nem
   o legado do V1.
3. O workflow [`container.yml`](../.github/workflows/container.yml) roda em
   push/PR pras duas branches: testes (incluindo `race`, `debugcards` e
   `integration` com PostgreSQL isolado), `vet`, build e, em PR, checagem da
   imagem Docker sem publicar.
4. Em push direto, após o `validate` passar, a imagem é publicada no GHCR:

   | Branch | Tags |
   |---|---|
   | `main` | `:lts`, `:latest`, `:sha-<commit>` |
   | `dev` | `:beta`, `:sha-<commit>` |

   Imagem: `ghcr.io/gr1ksdev/unokamikaze`. Cada tag é um manifesto OCI com
   variantes `linux/amd64` e `linux/arm64`.
