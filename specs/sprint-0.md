# Sprint 0: Setup

## Spec 0.1: Módulo Go e esqueleto da CLI

**Objetivo:** binário `mobdev` compilando, com os comandos vazios registrados.

**Escopo**
- `go mod init github.com/willGabriell/mobdev`.
- Estrutura de pastas do `CLAUDE.md` (pastas vazias com `.gitkeep` onde ainda não houver código).
- Cobra com os subcomandos `start`, `stop`, `status`, `logs`, `devices`, `eval`, `reload`, `mcp`, `version`. Todos, exceto `version`, só imprimem `não implementado` e saem com código 1.
- Flag global `--json`.
- `mobdev version` imprime versão, commit e data de build (injetados com `-ldflags`).

**Critérios de aceite**
- `go build ./cmd/mobdev` funciona.
- `mobdev --help` lista todos os subcomandos.
- `mobdev version --json` imprime `{"version":"dev","commit":"...","date":"..."}`.

**Commit:** `chore: estrutura inicial e esqueleto da CLI`

---

## Spec 0.2: Makefile, lint e CI

**Escopo**
- `Makefile` com `build`, `test`, `lint`, `run`.
- `golangci-lint` com config mínima (`govet`, `staticcheck`, `errcheck`, `gofmt`).
- GitHub Actions: build e testes em `ubuntu-latest`, `windows-latest` e `macos-latest`.
- `.gitignore` com `bin/` e `dist/`.

**Critérios de aceite**
- `make test` e `make lint` passam localmente.
- Pipeline verde nos três sistemas.

**Commit:** `chore: makefile, lint e CI`

---

## Spec 0.3: Página de teste

**Objetivo:** um alvo simples para testar o proxy sem depender de um projeto real.

**Escopo**
- `testdata/site/index.html` com botões que disparam: `console.log` com objeto, `console.error`, erro não tratado, promise rejeitada, `fetch` para uma URL 404, `fetch` para um host inexistente e um objeto com referência circular.
- `testdata/site/no-head.html` sem tag `<head>`.
- Comando escondido `mobdev dev-serve --port 5050` que serve `testdata/site` (usado nos testes manuais e nos testes de integração).

**Critérios de aceite**
- `mobdev dev-serve` serve a página e cada botão gera o comportamento esperado no console do desktop.

**Commit:** `test: página de teste com cenários de erro`
