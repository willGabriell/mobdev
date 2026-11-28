# Sprint 2: Sessão e CLI para agente

Ao fim desta sprint o agente consegue usar o mobdev só pelo terminal: sobe a sessão em background, lê logs com cursor e encerra.

## Spec 2.1: Store em JSONL

**Escopo** (`internal/store`)
- `Store.Append(evt)` grava uma linha JSON e faz flush.
- Índice em memória `seq -> offset`.
- `Store.Read(q Query) ([]Event, nextCursor int64)` com filtros: `since` (seq exclusivo), `limit` (padrão 100, máximo 1000), `levels`, `types`, `deviceId`, `contains` (substring na mensagem).
- Ao reabrir um arquivo existente, reconstrói o índice.

**Critérios de aceite**
- Testes: append e leitura, paginação por cursor sem duplicar nem perder eventos, filtros combinados, reabertura do arquivo.

**Commit:** `feat(store): gravação e leitura de eventos em jsonl`

---

## Spec 2.2: Sessão e daemon em background

**Escopo** (`internal/session`)
- `mobdev start <porta>` sem `--foreground` sobe o processo em background (re-executa o próprio binário com uma flag interna) e retorna quando a sessão estiver pronta.
- Cria `~/.mobdev/sessions/<id>/` com `session.json` e `events.jsonl`; atualiza `~/.mobdev/current`.
- Saída do `start` (texto e `--json`): id da sessão, URLs locais, URL pública (vazia até a sprint 3), caminho do `events.jsonl`. O QR code continua aparecendo no modo texto.
- Se já houver sessão ativa para a mesma porta, reutiliza e informa.
- `mobdev stop` encerra a sessão atual (ou `--session <id>`).
- `mobdev status [--json]`: sessão ativa, uptime, aparelhos conectados, total de eventos.
- Limpa sessões órfãs (pid morto) ao rodar qualquer comando.

**Critérios de aceite**
- `start`, `status` e `stop` funcionam em Linux, macOS e Windows.
- `start` duas vezes na mesma porta não sobe dois daemons.

**Commit:** `feat(session): daemon em background e ciclo de vida da sessão`

---

## Spec 2.3: API de controle local

**Escopo** (`internal/control`)
- Servidor HTTP em `127.0.0.1:<porta aleatória>`, token de 32 bytes salvo no `session.json` (arquivo com permissão 0600).
- Endpoints (todos exigem `Authorization: Bearer <token>`):
  - `GET /status`
  - `GET /devices`
  - `GET /events?since=&limit=&level=&type=&device=&contains=`
  - `GET /events/wait?since=&timeout=` (long polling, retorna assim que houver evento novo ou no timeout, máximo 60s)
- Cliente Go em `internal/control/client.go`, usado pela CLI e pelo MCP.

**Critérios de aceite**
- Testes: sem token retorna 401, filtros iguais aos do store, long polling retorna antes do timeout quando chega evento.

**Commit:** `feat(control): api de controle local`

---

## Spec 2.4: `logs` e `devices`

**Escopo**
- `mobdev logs [--since N] [--limit N] [--level error,warn] [--type ...] [--device id] [--contains txt] [--follow] [--json]`.
  - Texto: mesmo formato do foreground.
  - `--json`: `{"events":[...],"nextCursor":N}`.
  - `--follow`: usa o long polling e fica imprimindo (em JSON, uma linha por evento).
- `mobdev logs --last-error`: atalho para o erro mais recente com stack completa.
- `mobdev devices [--json]`: id, nome curto, user agent, viewport, `isSecureContext`, conectado ou não, `lastSeen`.

**Critérios de aceite**
- Um agente consegue: `mobdev start 5050 --json`, `mobdev logs --level error --json`, guardar o `nextCursor` e pedir só o que é novo.

**Commit:** `feat(cli): comandos logs e devices com saída json`

---

## Spec 2.5: Documentação de uso para agentes

**Escopo**
- `docs/AGENT_USAGE.md`: fluxo recomendado (start, reproduzir, ler erros com cursor, corrigir, conferir de novo), exemplos de cada comando com saída JSON, códigos de saída.
- Seção pronta para colar no `CLAUDE.md` de outros projetos, explicando ao Claude Code como usar o mobdev.

**Commit:** `docs: guia de uso do mobdev por agentes`
