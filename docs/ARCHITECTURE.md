# Arquitetura

## Visão geral

```
 Celular (Safari/Chrome)                      Computador
 ┌──────────────────────┐      túnel HTTPS    ┌──────────────────────────────────────────┐
 │ página do app        │ ─────────────────▶  │ mobdev daemon                            │
 │ + agent.js injetado  │                     │                                          │
 │   console, erros,    │ ◀── WS /__mobdev ─▶ │  proxy público :8787 ──▶ dev server:4200 │
 │   rede, comandos     │                     │  hub (aparelhos)                         │
 └──────────────────────┘                     │  store ──▶ ~/.mobdev/sessions/<id>/      │
                                              │             events.jsonl                 │
                                              │  API de controle 127.0.0.1:<porta>       │
                                              └───────────────▲──────────────────────────┘
                                                              │ HTTP + token
                                              ┌───────────────┴───────────┐
                                              │ mobdev logs / eval / ...  │
                                              │ mobdev mcp (stdio)        │◀── Claude Code
                                              └───────────────────────────┘
```

## Componentes

### Proxy público
- `httputil.ReverseProxy` apontando para o dev server (`http://localhost:<porta>`).
- Reescreve o header `Host` para o host do alvo. Isso evita os bloqueios de host do Vite e do Angular quando o acesso vem pelo túnel.
- Remove `Accept-Encoding` da requisição para o alvo, para receber HTML sem compressão e conseguir injetar o script.
- Em respostas `text/html`, injeta `<script src="/__mobdev/agent.js?k=<deviceKey>"></script>` logo após `<head>` (ou no início do body, se não houver head). Ajusta `Content-Length`.
- Se houver `Content-Security-Policy` na resposta, adiciona a origem do próprio proxy em `script-src` e `connect-src` (comportamento desligável com `--keep-csp`).
- Repassa upgrades de WebSocket (HMR) normalmente.
- Rotas reservadas em `/__mobdev/`: `agent.js` e `ws`.

### agent.js
- Gera um `deviceId` persistido em `localStorage` (fallback em memória).
- Envia `hello` com informações do aparelho: user agent, viewport, `devicePixelRatio`, `isSecureContext`, safe areas, modo standalone, idioma.
- Hooks: `console.*`, `window.onerror`, `unhandledrejection`, `fetch` e `XMLHttpRequest` (só falhas e status >= 400 no MVP), mudanças de rota (`pushState`, `popstate`), `visibilitychange`.
- Serialização segura: referências circulares, `Error`, nós do DOM, limite de profundidade (4) e de tamanho (8 KB por evento).
- Buffer de até 500 eventos enquanto o WebSocket está fora, reconexão com backoff exponencial, `sendBeacon` no `pagehide`.
- Recebe comandos (`eval`, `reload`, `dom_snapshot`) e responde com `command_result`.

### Hub
- Mantém os aparelhos conectados e o último `hello` de cada um.
- Recebe eventos, atribui `seq` monotônico por sessão e manda para o store.
- Roteia comandos da API de controle para um aparelho e espera o resultado com timeout.

### Store
- Arquivo `events.jsonl` por sessão, uma linha por evento, append only.
- Índice em memória de offsets para leitura por cursor sem ler o arquivo inteiro.

### Sessão
- `~/.mobdev/sessions/<id>/session.json`: id, pid, porta do alvo, porta do proxy, URL pública, porta e token da API de controle, data de início.
- `~/.mobdev/current` aponta para a sessão ativa.

### API de controle
- Só em `127.0.0.1`, porta aleatória, header `Authorization: Bearer <controlToken>`.
- É a única forma de ler eventos e enviar comandos. A CLI e o servidor MCP são clientes dela.

### Servidor MCP
- `mobdev mcp` roda via stdio e fala com a API de controle da sessão ativa.
- Pode iniciar uma sessão se não houver nenhuma (`start_session`).

## Formato do evento

```json
{
  "seq": 42,
  "ts": "2026-11-28T20:15:03.120Z",
  "deviceId": "d_8f2a",
  "type": "console",
  "level": "error",
  "message": "Cannot read properties of undefined (reading 'id')",
  "args": ["..."],
  "stack": "TypeError: ...\n    at ...",
  "pageUrl": "https://abc.trycloudflare.com/matricula",
  "extra": {}
}
```

Tipos: `hello`, `console`, `error`, `unhandledrejection`, `network`, `navigation`, `visibility`, `command_result`, `disconnect`.
Níveis (quando aplicável): `debug`, `log`, `info`, `warn`, `error`.

## Modelo de segurança

| Superfície | Exposta onde | Proteção |
|---|---|---|
| Proxy e app | Rede/túnel | Só o que o dev server já serve |
| WebSocket dos aparelhos | Rede/túnel | `deviceKey` da sessão, só envia eventos e recebe comandos |
| API de controle | Só 127.0.0.1 | `controlToken` aleatório de 32 bytes |
| `eval` | Via API de controle | Desligado por padrão, exige `--allow-eval` no start |

O aparelho nunca consegue enviar comandos para o computador. Comandos só nascem da API de controle.
