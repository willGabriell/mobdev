# Sprint 3: Túnel e HTTPS

Ao fim desta sprint o celular acessa o projeto por HTTPS, inclusive no 4G, e o mobdev avisa sobre os problemas mais comuns de ambiente.

## Spec 3.1: Túnel rápido com cloudflared

**Escopo** (`internal/tunnel`)
- `mobdev start <porta> --tunnel` executa `cloudflared tunnel --url http://localhost:<proxy-port>`.
- Lê a saída do processo e extrai a URL `https://*.trycloudflare.com` (timeout de 30s).
- Salva a URL no `session.json`; o QR code passa a usar a URL pública.
- Se o `cloudflared` não estiver no PATH, erro claro com instrução de instalação por sistema (winget, brew, apt).
- Encerrar a sessão encerra o processo do túnel. Se o túnel cair, registra evento `tunnel_down` e tenta subir de novo uma vez.

**Critérios de aceite**
- Celular no 4G abre a página de teste pela URL pública e os logs chegam.

**Commit:** `feat(tunnel): túnel https com cloudflared`

---

## Spec 3.2: Túnel nomeado com hostname fixo

**Objetivo:** URL estável para cadastrar como redirect URI de OAuth e endpoint de webhook.

**Escopo**
- `--tunnel-name <nome> --hostname <dev.seudominio.com>`: usa `cloudflared tunnel run` com um túnel já criado pelo usuário.
- Arquivo de config opcional `mobdev.yaml` na raiz do projeto alvo (porta, túnel, hostname, flags padrão), para não repetir flags.
- `docs/TUNNEL.md` com o passo a passo de criar o túnel nomeado uma vez.

**Critérios de aceite**
- Com o túnel configurado, `mobdev start` sem flags usa o hostname fixo do `mobdev.yaml`.

**Commit:** `feat(tunnel): suporte a túnel nomeado e mobdev.yaml`

---

## Spec 3.3: CSP e compatibilidade do proxy

**Escopo**
- Se a resposta HTML tiver `Content-Security-Policy`, adiciona `'self'` (a origem do proxy) em `script-src` e `connect-src`, preservando o resto da política. Se a política usar nonce, inclui o nonce na tag injetada.
- `--keep-csp` desliga essa alteração.
- Reescreve redirects (`Location`) que apontem para `localhost:<porta-alvo>` para a origem pública.

**Critérios de aceite**
- Testes com políticas comuns (com e sem nonce, com `default-src` apenas).

**Commit:** `feat(proxy): ajuste de csp e reescrita de redirects`

---

## Spec 3.4: Diagnóstico de ambiente

**Objetivo:** avisar o agente e o usuário sobre causas comuns de bug "só no mobile" que são de ambiente, não de código.

**Escopo**
- Ao receber `hello`, o hub gera eventos `type: "diagnostic"` quando:
  - `isSecureContext` é falso (APIs de câmera, geolocalização, service worker e clipboard não vão funcionar);
  - a página foi carregada por HTTPS e há requests para `http://` (mixed content);
  - o cliente de HMR falhou ao conectar (detectar erros de WebSocket para portas como 5173 ou 4200 no console) com a dica de `server.hmr.clientPort: 443` no Vite ou equivalente no Angular.
- `mobdev doctor [--json]`: lista os diagnósticos ativos da sessão.

**Critérios de aceite**
- Acessar pelo IP local sem HTTPS gera o diagnóstico de contexto inseguro.

**Commit:** `feat: diagnósticos de ambiente e comando doctor`
