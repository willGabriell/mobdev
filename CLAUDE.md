# Convenções do projeto mobdev

## Stack

- Go 1.23 ou superior, binário único `mobdev`.
- CLI: `github.com/spf13/cobra`.
- WebSocket: `github.com/coder/websocket`.
- QR no terminal: `github.com/mdp/qrterminal/v3`.
- MCP: SDK oficial `github.com/modelcontextprotocol/go-sdk` (confira a API da versão mais recente antes de usar).
- TUI (sprint 6): `github.com/charmbracelet/bubbletea` e `lipgloss`.
- Script injetado no navegador: JavaScript puro (ES2017, sem build step), embutido no binário com `go:embed`.

## Estrutura de pastas

```
cmd/mobdev/          main.go
internal/cli/        comandos cobra
internal/proxy/      proxy reverso e injeção do script
internal/hub/        conexões dos aparelhos (WebSocket) e roteamento de comandos
internal/store/      gravação e leitura do events.jsonl
internal/session/    ciclo de vida da sessão, arquivos em ~/.mobdev
internal/control/    API de controle local (127.0.0.1)
internal/tunnel/     integração com cloudflared
internal/mcp/        servidor MCP
web/agent/           agent.js (embutido)
testdata/            páginas HTML de teste
```

## Regras

- Uma spec por commit. Não implemente nada fora do escopo da spec pedida.
- Nao referencie em nenhum momento as specs nos commits (feat(spec-1): ...)
- Toda saída de comando que o agente pode consumir precisa ter `--json`.
- Nunca exponha a API de controle fora de `127.0.0.1`.
- O `agent.js` nunca pode quebrar a página: todo hook fica em `try/catch` e preserva o comportamento original.
- Testes: `go test ./...` precisa passar antes de cada commit. Use `httptest` para proxy e API de controle.
- Logs internos do mobdev vão para stderr; stdout é só para a saída do comando.
- Mensagens de commit no formato Conventional Commits (`feat:`, `fix:`, `chore:`, `test:`, `docs:`).
