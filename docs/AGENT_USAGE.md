# Uso do mobdev por agentes

O mobdev foi feito para ser operado por um agente (Claude Code) só pelo terminal. Toda saída que o agente consome tem `--json`; logs internos vão para stderr e stdout é só a saída do comando.

## Fluxo recomendado

1. **Subir a sessão** na porta do dev server:
   ```
   mobdev start 5173 --json
   ```
   Peça ao usuário para abrir no celular uma das `localUrls` (ou a `publicUrl`, se houver).
2. **Marcar o ponto de partida**: guarde o `lastSeq` de `mobdev status --json` (campo `runtime.lastSeq`) como cursor.
3. **Reproduzir**: peça ao usuário para executar a ação no aparelho.
4. **Ler só os erros novos**:
   ```
   mobdev logs --since <cursor> --level error --json
   ```
   Guarde o `nextCursor` da resposta para a próxima leitura.
5. **Corrigir** o código com base na `message` e na `stack`.
6. **Conferir de novo**: peça para repetir a ação e leia a partir do último `nextCursor`. Nenhum erro novo = correção confirmada.
7. **Encerrar**: `mobdev stop`.

Para esperar um evento sem ficar em loop, use `mobdev logs --follow --json` (uma linha JSON por evento) ou o servidor MCP (`wait_for_events`).

## Comandos

### `mobdev start <porta> [--proxy-port N] [--foreground] [--json]`

Sobe um daemon em background e retorna quando a sessão está pronta. Se já houver sessão para a mesma porta, reutiliza (`"reused": true`).

```json
{"id":"20261128-173914-5a18","reused":false,"targetPort":5173,"proxyPort":8787,
 "localUrls":["http://192.168.0.12:8787","http://localhost:8787"],"publicUrl":"",
 "eventsPath":"/home/voce/.mobdev/sessions/20261128-173914-5a18/events.jsonl"}
```

`--foreground` roda no terminal atual imprimindo os logs (uso humano).

### `mobdev status [--json]`

```json
{"active":true,
 "session":{"id":"20261128-173914-5a18","pid":4242,"targetPort":5173,"proxyPort":8787,
            "localUrls":["http://192.168.0.12:8787"],"publicUrl":"","eventsPath":"...","startedAt":"2026-11-28T20:39:14Z"},
 "runtime":{"startedAt":"2026-11-28T20:39:14Z","uptimeSeconds":95,"devicesConnected":1,"devicesTotal":1,"totalEvents":12,"lastSeq":12}}
```

Sem sessão: `{"active":false}` (código 0).

### `mobdev logs [filtros] [--json]`

| Flag | Efeito |
|---|---|
| `--since N` | só eventos com `seq > N` (cursor) |
| `--limit N` | padrão 100, máximo 1000 |
| `--level error,warn` | níveis: `debug`, `log`, `info`, `warn`, `error` |
| `--type console,network` | tipos: `hello`, `console`, `error`, `unhandledrejection`, `network`, `navigation`, `visibility`, `disconnect`, ... |
| `--device <id>` | só um aparelho |
| `--contains <txt>` | texto na mensagem (sem diferenciar maiúsculas) |
| `--follow` | long polling; sem `--since`, só eventos novos |
| `--last-error` | erro mais recente com stack e 10 eventos anteriores |

```json
{"events":[{"seq":4,"ts":"2026-11-28T20:40:14.12Z","deviceId":"d_a6141e1d","type":"error","level":"error",
  "message":"Cannot read properties of undefined (reading 'id')",
  "stack":"TypeError: Cannot read properties of undefined (reading 'id')\n    at HTMLButtonElement.<anonymous> (http://192.168.0.12:8787/:40:20)",
  "pageUrl":"http://192.168.0.12:8787/","extra":{"clientTs":"2026-11-28T20:40:14.122Z","lineno":40,"colno":20}}],
 "nextCursor":5}
```

O `nextCursor` avança também sobre eventos que os filtros descartaram, então usar sempre o último `nextCursor` não duplica nem perde nada.

`--last-error --json`:

```json
{"event":{"seq":4,"type":"error","level":"error","message":"...","stack":"..."},
 "context":[{"seq":1,"type":"hello"},{"seq":2,"type":"console","level":"log","message":"..."}]}
```

Sem erros: `{"event":null,"context":[]}`.

### `mobdev devices [--json]`

```json
{"devices":[{"id":"d_a6141e1d","name":"iPhone Safari","userAgent":"Mozilla/5.0 (iPhone; ...)",
  "viewport":{"width":390,"height":844},"isSecureContext":false,"connected":true,
  "lastSeen":"2026-11-28T20:40:14Z","pageUrl":"http://192.168.0.12:8787/"}]}
```

### `mobdev stop [--session <id>] [--json]`

```json
{"stopped":"20261128-173914-5a18"}
```

## Códigos de saída

| Código | Significado |
|---|---|
| 0 | sucesso |
| 1 | erro (mensagem em stderr, ou `{"error":"..."}` em stdout com `--json`) |
| 2 | nenhuma sessão ativa (rode `mobdev start <porta>`) |

## Para colar no `CLAUDE.md` de outros projetos

```markdown
## Depuração no celular (mobdev)

Para bugs que só acontecem no celular, use o mobdev:

- `mobdev start <porta-do-dev-server> --json` sobe a sessão. Peça ao usuário para abrir a URL de `localUrls` (ou `publicUrl`) no celular.
- Antes de pedir ao usuário que reproduza o bug, guarde `runtime.lastSeq` de `mobdev status --json`.
- Depois, `mobdev logs --since <lastSeq> --level error --json` traz só os erros novos com stack. Guarde `nextCursor` para a próxima leitura.
- `mobdev logs --last-error --json` mostra o erro mais recente com os 10 eventos anteriores.
- `mobdev devices --json` mostra o aparelho (user agent, viewport, `isSecureContext`).
- Código de saída 2 = não há sessão ativa.
- Ao terminar: `mobdev stop`.
```
