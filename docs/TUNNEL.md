# Túnel nomeado com hostname fixo

O `mobdev start --tunnel` cria um túnel rápido com URL aleatória (`https://*.trycloudflare.com`) que muda a cada sessão. Para cadastrar uma redirect URI de OAuth ou um endpoint de webhook você precisa de uma URL estável. Para isso, crie uma vez um túnel nomeado no seu domínio na Cloudflare.

## Pré-requisitos

- `cloudflared` instalado:
  - Windows: `winget install --id Cloudflare.cloudflared`
  - macOS: `brew install cloudflared`
  - Linux: pacote `cloudflared` (apt/rpm) ou binário em https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/
- Um domínio com DNS gerenciado pela Cloudflare (o plano gratuito serve).

## Passo a passo (uma vez só)

1. Autentique o `cloudflared` na sua conta. O navegador abre para você escolher o domínio:
   ```
   cloudflared tunnel login
   ```
2. Crie o túnel (o nome é seu, aqui `mobdev-dev`):
   ```
   cloudflared tunnel create mobdev-dev
   ```
   Isso grava as credenciais em `~/.cloudflared/<id-do-tunel>.json`.
3. Aponte um hostname para o túnel:
   ```
   cloudflared tunnel route dns mobdev-dev dev.seudominio.com
   ```

Pronto. Não é preciso criar `config.yml`: o mobdev passa `--url` para o `cloudflared tunnel run` apontando para o proxy local.

## Usando no mobdev

Pela linha de comando:

```
mobdev start 5173 --tunnel-name mobdev-dev --hostname dev.seudominio.com
```

Ou com um `mobdev.yaml` na raiz do projeto, para não repetir flags:

```yaml
port: 5173            # porta do dev server
proxyPort: 8787       # opcional
tunnelName: mobdev-dev
hostname: dev.seudominio.com
```

Com o arquivo, basta `mobdev start` (sem argumentos). Flags passadas na linha de comando têm prioridade sobre o arquivo.

A URL pública da sessão passa a ser `https://dev.seudominio.com` e o QR code usa ela.

## Dicas

- Cadastre `https://dev.seudominio.com/...` como redirect URI de OAuth ou webhook; ela não muda entre sessões.
- Se o dev server bloquear hosts desconhecidos, o mobdev já reescreve o `Host` para `localhost:<porta>`. Mesmo assim, o HMR pode precisar de ajuste (veja `mobdev doctor`).
- Só uma sessão por vez pode usar o mesmo túnel nomeado.
