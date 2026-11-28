# Sprint 1: Core, proxy e captura

Ao fim desta sprint: `mobdev start 5050 --foreground` mostra um QR code, você abre no celular pela rede local e vê os logs do aparelho no terminal.

## Spec 1.1: Proxy reverso com injeção do script

**Escopo** (`internal/proxy`)
- `proxy.New(target *url.URL, opts Options) http.Handler`.
- Reescreve `Host` para o host do alvo e remove `Accept-Encoding` da requisição.
- Em respostas com `Content-Type` `text/html`, injeta a tag `<script src="/__mobdev/agent.js?k=<deviceKey>"></script>`:
  - logo após a abertura de `<head ...>` (case insensitive);
  - se não houver head, logo após `<body ...>`;
  - se não houver nenhum dos dois, no início do documento.
- Atualiza `Content-Length` e remove `ETag` das respostas modificadas.
- Não toca em respostas que não sejam HTML.
- Upgrades de WebSocket passam direto.
- Escuta em `0.0.0.0:<porta>` (padrão 8787, flag `--proxy-port`).

**Fora de escopo:** CSP (spec 3.3), túnel.

**Critérios de aceite**
- Testes com `httptest` cobrindo: HTML com head, sem head, sem head e sem body, JSON intocado, resposta gzip do alvo (deve chegar sem compressão), WebSocket repassado.

**Commit:** `feat(proxy): proxy reverso com injeção do agent.js`

---

## Spec 1.2: agent.js básico

**Escopo** (`web/agent/agent.js`, embutido com `go:embed`)
- IIFE, sem dependências, protegido contra carga dupla (`window.__mobdev`).
- `deviceId` em `localStorage` (fallback em memória).
- Conecta em `wss://` ou `ws://` (mesmo protocolo da página) em `/__mobdev/ws?k=<deviceKey>&d=<deviceId>`.
- Envia `hello` com user agent, viewport, `devicePixelRatio`, `isSecureContext`, idioma, `pageUrl`.
- Hooks de `console.debug/log/info/warn/error`, preservando a chamada original.
- Hooks de `window.addEventListener('error')` e `unhandledrejection`, com `stack` quando houver.
- Serialização segura conforme `docs/ARCHITECTURE.md` (circular, Error, nós do DOM, profundidade 4, 8 KB).
- Buffer de 500 eventos quando desconectado e reconexão com backoff (1s, 2s, 4s, até 30s).
- Todo hook em `try/catch`. Um erro no agent nunca pode chegar à página.

**Critérios de aceite**
- Teste manual com a página de teste: todos os botões geram eventos corretos.
- A página continua funcionando se o WebSocket estiver bloqueado.

**Commit:** `feat(agent): captura de console e erros no navegador`

---

## Spec 1.3: Hub de aparelhos e WebSocket

**Escopo** (`internal/hub`)
- Rota `/__mobdev/agent.js` servindo o script embutido, com `Cache-Control: no-store`.
- Rota `/__mobdev/ws` validando `k` (rejeita com 401 se inválido).
- `Hub` guarda aparelhos conectados com o `hello` mais recente, `connectedAt` e `lastSeen`.
- Atribui `seq` monotônico e `ts` do servidor a cada evento (mantém o `ts` do cliente em `extra.clientTs`).
- Emite evento `disconnect` quando o WebSocket fecha.
- Canal de saída (`Subscribe()`) para quem quiser consumir os eventos.

**Critérios de aceite**
- Testes com cliente WebSocket falso: key inválida é recusada, eventos ganham `seq` em ordem, desconexão gera evento.

**Commit:** `feat(hub): conexão dos aparelhos via websocket`

---

## Spec 1.4: `mobdev start --foreground` com saída no terminal

**Escopo**
- `mobdev start <porta-alvo> --foreground`: sobe proxy e hub, gera `deviceKey` aleatória e imprime os logs dos aparelhos no stdout.
- Formato: `HH:MM:SS [iPhone Safari] ERROR mensagem`, com cor por nível (sem cor se não for TTY ou com `--no-color`).
- Nome curto do aparelho derivado do user agent (`iPhone Safari`, `iPhone Chrome`, `Android Chrome`, `Desktop Chrome`, ...).
- Na inicialização: detecta os IPs da rede local, imprime as URLs e um QR code da primeira URL.
- Ctrl+C encerra de forma limpa.

**Critérios de aceite**
- Com `mobdev dev-serve` rodando e `mobdev start 5050 --foreground`, abrir o QR no celular mostra os logs da página de teste no terminal.

**Commit:** `feat(cli): start em foreground com logs e QR code`
