# Sprint 4: Servidor MCP

Ao fim desta sprint o Claude Code usa o mobdev como ferramenta nativa, sem depender de parsear saída de terminal.

## Spec 4.1: Esqueleto do servidor MCP

**Escopo** (`internal/mcp`)
- `mobdev mcp` sobe um servidor MCP via stdio usando o SDK oficial em Go.
- Descobre a sessão ativa por `~/.mobdev/current` e conversa com ela pelo cliente da API de controle.
- Se não houver sessão, as tools que dependem dela retornam erro claro sugerindo `start_session`.
- Instruções do servidor (campo de instructions do MCP) explicando o fluxo recomendado em poucas linhas.

**Critérios de aceite**
- `claude mcp add mobdev -- mobdev mcp` registra o servidor e as tools aparecem no Claude Code.

**Commit:** `feat(mcp): servidor mcp via stdio`

---

## Spec 4.2: Tools de sessão

| Tool | Entrada | Saída |
|---|---|---|
| `start_session` | `port`, `tunnel?`, `allowEval?` | id, URLs locais, URL pública, aviso para o usuário escanear o QR |
| `stop_session` | nenhuma | ok |
| `get_status` | nenhuma | sessão, uptime, aparelhos, total de eventos, diagnósticos |

- `start_session` reaproveita a sessão existente na mesma porta.
- A resposta de `start_session` inclui um texto pronto para o agente repassar ao usuário ("abra esta URL no celular").

**Commit:** `feat(mcp): tools de ciclo de vida da sessão`

---

## Spec 4.3: Tools de leitura

| Tool | Entrada | Saída |
|---|---|---|
| `list_devices` | nenhuma | aparelhos com nome curto, UA, viewport, contexto seguro, conectado |
| `get_logs` | `since?`, `limit?` (padrão 50), `levels?`, `types?`, `deviceId?`, `contains?` | eventos e `nextCursor` |
| `get_last_error` | `deviceId?` | último erro com stack completa e os 10 eventos anteriores como contexto |
| `wait_for_events` | `since`, `timeoutSeconds?` (máx. 60), `levels?` | eventos novos ou vazio no timeout |

**Regras para não estourar o contexto do agente**
- Mensagens truncadas em 500 caracteres e `args` em 2 KB por evento na saída das tools (o JSONL guarda completo).
- `get_logs` sem filtros devolve no máximo 50 eventos e informa quantos foram omitidos.

**Critérios de aceite**
- Fluxo testado no Claude Code: iniciar sessão, pedir ao usuário para tocar no botão de erro, `wait_for_events`, ler a stack e apontar a linha do código.

**Commit:** `feat(mcp): tools de leitura de logs e aparelhos`

---

## Spec 4.4: Testes de integração do MCP

**Escopo**
- Teste que sobe sessão com `dev-serve`, conecta um aparelho falso via WebSocket, envia eventos e chama as tools pelo cliente MCP do SDK.

**Commit:** `test(mcp): testes de integração das tools`
