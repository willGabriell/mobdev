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

### `mobdev start [porta] [flags] [--json]`

Sobe um daemon em background e retorna quando a sessão está pronta. Se já houver sessão para a mesma porta, reutiliza (`"reused": true`). Sem porta, usa o `mobdev.yaml` do diretório atual (veja `docs/TUNNEL.md`).

| Flag | Efeito |
|---|---|
| `--tunnel` | túnel HTTPS rápido com o cloudflared (`publicUrl` = `https://*.trycloudflare.com`) |
| `--tunnel-name N --hostname H` | túnel nomeado com hostname fixo |
| `--allow-eval` | libera `mobdev eval` e a tool `eval_on_device` |
| `--keep-csp` | não mexe no `Content-Security-Policy` das páginas |
| `--proxy-port N` | porta do proxy (padrão 8787; sem a flag, tenta as seguintes se estiver ocupada) |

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

### `mobdev doctor [--json]`

Problemas de ambiente detectados nos aparelhos: `insecure_context` (página sem HTTPS), `mixed_content` (página HTTPS pedindo `http://`) e `hmr_failed` (cliente de HMR sem conexão pelo túnel), cada um com uma dica.

```json
{"diagnostics":[{"code":"insecure_context","deviceId":"d_e07e9699","message":"A página não está em contexto seguro (isSecureContext = false).",
  "hint":"Câmera, geolocalização, service worker, clipboard e outras APIs não vão funcionar. Acesse por HTTPS: `mobdev start <porta> --tunnel`.",
  "seq":2,"ts":"2026-11-28T20:47:55Z"}]}
```

### Ações no aparelho

`--device <id>` é opcional quando só há um aparelho conectado. Todo comando e resultado fica gravado no `events.jsonl` (tipos `command` e `command_result`).

| Comando | Efeito |
|---|---|
| `mobdev reload [--hard]` | recarrega a página e só retorna quando ela reconecta (`--hard` limpa CacheStorage e service workers) |
| `mobdev navigate /rota` | navega para um caminho da mesma origem e espera a página carregar |
| `mobdev eval "<código>"` | executa JavaScript na página (só com `mobdev start --allow-eval`); expressões devolvem o valor, blocos precisam de `return`, Promises são aguardadas; até 16 KB de código e 64 KB de resultado |

```json
{"deviceId":"d_a6141e1d","ok":true,"value":{"reloading":true,"hard":false},"pageUrl":"http://192.168.0.12:8787/"}
```

Se o aparelho responder com falha (`ok: false`), o JSON traz `error` e o código de saída é 1.

## Servidor MCP

```
claude mcp add mobdev -- mobdev mcp
```

| Tool | Para quê |
|---|---|
| `start_session` | sobe ou reaproveita a sessão (`port`, `tunnel?`, `allowEval?`) e devolve `messageForUser` para repassar ao usuário |
| `get_status` | uptime, aparelhos, `lastSeq` (cursor atual) e diagnósticos |
| `stop_session` | encerra a sessão |
| `list_devices` | aparelhos com user agent, viewport e `isSecureContext` |
| `get_logs` | eventos a partir de `since` (padrão 50, informa `omitted`); mensagens cortadas em 500 caracteres e args em 2 KB |
| `get_last_error` | último erro com stack completa e 10 eventos de contexto |
| `wait_for_events` | long polling a partir de `since` (até 60 s) |
| `reload_device`, `navigate_device` | recarregar e navegar, esperando a página voltar |
| `get_dom_snapshot` | árvore compacta do DOM com `selector` pronto nos elementos clicáveis |
| `get_computed_styles` | estilos computados e retângulo de um elemento |
| `interact` | `click`, `type` ou `scroll` sintéticos (não reproduzem gestos reais, teclado virtual nem prompts de permissão do iOS) |
| `eval_on_device` | executa JavaScript na página do usuário (só com `allowEval`) |

## Exemplo ponta a ponta: botão "Copiar código" que só quebra no celular

**Cenário.** Um app Vite (`npm run dev` na porta 5173) tem uma tela de pagamento com um botão "Copiar código PIX":

```js
// src/pagamento.js
document.querySelector('#copiar').addEventListener('click', async () => {
  await navigator.clipboard.writeText(codigoPix)
  mostrarAviso('Código copiado')
})
```

No desktop, em `http://localhost:5173`, funciona: `localhost` conta como contexto seguro. No celular, aberto pelo IP da rede (`http://192.168.0.12:8787`), a página não é contexto seguro, `navigator.clipboard` é `undefined` e o botão não faz nada. O usuário só vê "não copia no celular".

**1. Subir a sessão.** O agente chama `start_session` com `{"port": 5173}` e repassa `messageForUser` ("Abra no celular: http://192.168.0.12:8787 ..."). Com `list_devices` confirma que um `iPhone Safari` conectou, com `isSecureContext: false` e viewport 390x844. `get_status` traz `lastSeq: 3` e um diagnóstico `insecure_context`.

**2. Reproduzir.** Em vez de pedir ao usuário para tocar no botão, o agente usa `get_dom_snapshot` com `{"selector": "main"}`, acha `{"tag":"button","text":"Copiar código PIX","selector":"#copiar","visible":true}` e chama `interact` com `{"action":"click","selector":"#copiar"}`.

**3. Ler o erro.** `wait_for_events` com `{"since": 3, "levels": ["error"]}` retorna:

```json
{"events":[{"seq":6,"type":"unhandledrejection","level":"error",
  "message":"TypeError: undefined is not an object (evaluating 'navigator.clipboard.writeText')",
  "stack":"@http://192.168.0.12:8787/src/pagamento.js:3:28"}],"nextCursor":6,"timedOut":false}
```

`get_last_error` confirma a stack completa e mostra no contexto o `command` de `interact` logo antes. A stack aponta `src/pagamento.js:3`, e o diagnóstico `insecure_context` explica a causa: o bug é de ambiente, mas o código também não trata a ausência da API.

**4. Corrigir.** O agente troca a chamada por uma versão que detecta a API e tem fallback:

```js
async function copiar(texto) {
  if (navigator.clipboard && window.isSecureContext) {
    return navigator.clipboard.writeText(texto)
  }
  const campo = Object.assign(document.createElement('textarea'), { value: texto })
  campo.style.position = 'fixed'
  campo.style.opacity = '0'
  document.body.appendChild(campo)
  campo.select()
  document.execCommand('copy')
  campo.remove()
}
```

**5. Conferir.** O Vite faz HMR (ou o agente chama `reload_device`). O agente guarda o `nextCursor` (6), repete o `interact` e chama `wait_for_events` com `{"since": 6, "levels": ["error"], "timeoutSeconds": 10}`. Se vier `timedOut: true` sem eventos, nenhum erro novo: correção confirmada. Para conferir o caminho seguro também, o agente sugere ao usuário `mobdev start 5173 --tunnel` (HTTPS), onde a API nativa é usada.

**6. Encerrar** com `stop_session`.

O mesmo roteiro serve para bugs de viewport pequeno: `list_devices` mostra o viewport real, `get_computed_styles` com `{"selector": ".cartao", "properties": ["width", "overflow"]}` mostra o elemento estourando a largura, e o agente confere a correção de CSS com outro `get_computed_styles` depois do HMR.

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
- `mobdev devices --json` mostra o aparelho (user agent, viewport, `isSecureContext`); `mobdev doctor --json` lista problemas de ambiente (HTTPS, mixed content, HMR).
- `mobdev reload` e `mobdev navigate /rota` agem no aparelho e esperam a página voltar.
- Se houver o servidor MCP (`mobdev mcp`), prefira as tools: `wait_for_events`, `get_last_error`, `get_dom_snapshot`, `interact`.
- Código de saída 2 = não há sessão ativa.
- Ao terminar: `mobdev stop`.
```
