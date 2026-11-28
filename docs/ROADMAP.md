# Roadmap

O objetivo do MVP é chegar ao fim da sprint 5 com o fluxo completo: o agente sobe a sessão, lê os logs do celular, executa ações no aparelho e confirma a correção.

| Sprint | Tema | Entrega |
|---|---|---|
| 0 | Setup | Repo Go, CLI esqueleto, CI, página de teste |
| 1 | Core: proxy e captura | Proxy reverso com injeção do `agent.js`, logs do celular aparecendo no terminal, QR code |
| 2 | Sessão e CLI para agente | Daemon em background, `events.jsonl`, API de controle local, `logs`/`devices`/`stop` com `--json` e cursor |
| 3 | Túnel e HTTPS | Integração com cloudflared, URL fixa opcional, diagnóstico de contexto seguro e HMR |
| 4 | Servidor MCP | `mobdev mcp` com tools de sessão, logs e aparelhos |
| 5 | Ações no aparelho | `eval`, `reload`, snapshot do DOM, com autenticação e opt-in |
| 6 | Qualidade do sinal | Dedupe e agrupamento de erros, captura de rede detalhada, TUI de logs |
| 7 | Extras | Gravação e replay de interações, screenshot aproximado, source maps, Eruda sob demanda |

## Sprints 6 e 7 (a detalhar depois)

### Sprint 6
- 6.1 Agrupamento de erros por fingerprint (mensagem normalizada + topo da stack) com contagem; `mobdev errors --json` e tool MCP `get_error_groups`.
- 6.2 Captura de rede detalhada: método, URL, status, duração, tamanho, CORS e mixed content; filtro `--type network`.
- 6.3 TUI (`mobdev start` em modo interativo): lista de aparelhos, stream de logs com filtro por nível e busca.
- 6.4 Limites de ruído: rate limit por aparelho, truncamento configurável, rotação do JSONL.

### Sprint 7
- 7.1 Gravação de interações (cliques, inputs, scroll, navegação) com seletores estáveis e replay via `eval`.
- 7.2 Screenshot aproximado com html2canvas carregado sob demanda (deixar claro que não é a renderização real do WebKit).
- 7.3 Resolução de stack traces com source maps do dev server.
- 7.4 Comando `mobdev devtools` que injeta o Eruda no aparelho para depuração manual.
- 7.5 Suporte a ngrok como alternativa ao cloudflared.
