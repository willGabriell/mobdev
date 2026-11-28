# mobdev

Depuração de aplicações web em celulares reais (iPhone e Android) a partir do seu computador, pensada para ser usada tanto por você quanto por um agente (Claude Code).

```
mobdev start 4200
```

Um comando sobe um proxy na frente do seu dev server, injeta um script de captura no HTML, mostra um QR code no terminal (e, com `--tunnel`, abre um túnel HTTPS) e passa a gravar tudo que acontece no celular (console, erros, requests com falha) num arquivo JSONL que o agente consegue ler.

## Por que existe

- Bugs "só no mobile" são difíceis de reproduzir localmente.
- No iPhone, o Web Inspector do Safari exige um Mac.
- Ferramentas de agente (Playwright MCP, Chrome DevTools MCP) usam navegadores de desktop ou emulação, nunca o WebKit de um iPhone real.

## Instalação

Baixe o binário da sua plataforma na página de releases, ou compile:

```
go install github.com/willGabriell/mobdev/cmd/mobdev@latest
```

Para HTTPS e acesso fora da rede local, instale o [cloudflared](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/) (`winget install --id Cloudflare.cloudflared`, `brew install cloudflared` ou `apt install cloudflared`).

## Uso rápido

```
mobdev start 5173 --foreground     # você: QR code e logs coloridos no terminal
mobdev start 5173 --json           # agente: daemon em background, saída JSON
mobdev logs --level error --json   # erros com stack, com cursor (nextCursor)
mobdev stop
```

Abra no celular a URL do QR code (mesma rede Wi-Fi) ou a URL pública do `--tunnel`.

| Comando | O que faz |
|---|---|
| `start [porta]` | sobe a sessão (`--tunnel`, `--tunnel-name/--hostname`, `--allow-eval`, `--keep-csp`, `--proxy-port`, `--foreground`) |
| `status` | sessão ativa, uptime, aparelhos e total de eventos |
| `logs` | eventos com filtros (`--since`, `--level`, `--type`, `--device`, `--contains`), `--follow` e `--last-error` |
| `devices` | aparelhos com user agent, viewport e contexto seguro |
| `doctor` | problemas de ambiente: sem HTTPS, mixed content, HMR pelo túnel |
| `reload`, `navigate` | recarrega ou navega o aparelho e espera a página voltar |
| `eval` | executa JavaScript na página (só com `--allow-eval`) |
| `mcp` | servidor MCP via stdio |
| `stop` | encerra a sessão |

Todo comando aceita `--json`. Os detalhes, exemplos de saída e um fluxo ponta a ponta estão em [docs/AGENT_USAGE.md](docs/AGENT_USAGE.md).

## Com o Claude Code

```
claude mcp add mobdev -- mobdev mcp
```

O agente passa a ter tools como `start_session`, `wait_for_events`, `get_last_error`, `get_dom_snapshot` e `interact`: sobe a sessão, pede para você abrir a URL no celular, dispara a interação, lê a stack e confere a correção.

## Segurança

- A API de controle só escuta em `127.0.0.1` e exige um token aleatório de 32 bytes guardado em `~/.mobdev/sessions/<id>/session.json` (permissão 0600).
- O aparelho nunca envia comandos ao computador; comandos só saem da API de controle.
- `eval` fica desligado por padrão e exige `--allow-eval`.
- O proxy expõe na rede (ou no túnel) só o que o seu dev server já serve.

## Como este repositório está organizado

| Caminho | Conteúdo |
|---|---|
| `CLAUDE.md` | Convenções para o Claude Code seguir neste repo |
| `docs/ROADMAP.md` | Visão das sprints 0 a 7 |
| `docs/ARCHITECTURE.md` | Componentes, fluxo de dados, formato dos eventos, modelo de segurança |
| `docs/AGENT_USAGE.md` | Guia de uso por agentes, com exemplos JSON |
| `docs/TUNNEL.md` | Túnel nomeado com hostname fixo |
| `specs/sprint-N.md` | Specs numeradas (N.1, N.2, ...) de cada sprint |

## Desenvolvimento

```
make build   # bin/mobdev
make test
make lint
mobdev dev-serve --port 5050 &   # página de teste com cenários de erro
mobdev start 5050 --foreground
```

Releases: `git tag vX.Y.Z && git push --tags` dispara o GoReleaser (binários para Windows, macOS e Linux, amd64 e arm64).

## Como usar as specs com o Claude Code

1. Abra o Claude Code na raiz do repositório.
2. Peça uma spec por vez: `implemente a spec 1.2 de specs/sprint-1.md`.
3. Revise, rode os critérios de aceite e faça um commit por spec, usando a mensagem sugerida no fim de cada uma.
4. Só avance para a próxima depois que os critérios de aceite passarem.
