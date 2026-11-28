# Sprint 5: Ações no aparelho

Ao fim desta sprint o agente fecha o ciclo sozinho: dispara a interação no celular, lê o resultado e confirma a correção. Esta é a sprint mais sensível em segurança.

## Spec 5.1: Canal de comandos

**Escopo**
- Hub: `SendCommand(deviceId, cmd, timeout) (Result, error)`. Cada comando tem `id`, `name`, `payload`.
- agent.js: recebe `{type:"command", id, name, payload}` e responde `{type:"command_result", id, ok, value?, error?}`.
- Timeout padrão de 10s. Se o aparelho desconectar durante o comando, retorna erro.
- Se houver um único aparelho conectado, `deviceId` é opcional em todos os comandos.
- Todo comando e resultado é gravado no JSONL (auditoria).

**Critérios de aceite**
- Teste com aparelho falso: resultado chega, timeout funciona, desconexão retorna erro.

**Commit:** `feat(hub): canal de comandos para os aparelhos`

---

## Spec 5.2: `reload` e `navigate`

**Escopo**
- Comandos `reload` (com `hard?`) e `navigate` (`path`, só caminhos relativos à origem da página).
- CLI: `mobdev reload [--device id]`, `mobdev navigate /rota`.
- API de controle: `POST /devices/{id}/reload`, `POST /devices/{id}/navigate`.
- Tools MCP: `reload_device`, `navigate_device`.
- O agente aguarda o próximo `hello` do aparelho antes de responder sucesso.

**Commit:** `feat: comandos reload e navigate`

---

## Spec 5.3: `eval` com opt-in

**Escopo**
- Só disponível se a sessão foi iniciada com `--allow-eval` (ou `allowEval: true` no `start_session`). Caso contrário, erro explicando como habilitar.
- Comando `eval` com `code` (string). O agent.js executa com `new Function`, aguarda se o retorno for Promise e serializa o valor com a mesma serialização segura.
- Se a página tiver CSP sem `unsafe-eval`, retorna erro claro informando o motivo.
- CLI: `mobdev eval "<código>" [--device id] [--json]`.
- API: `POST /devices/{id}/eval`.
- Tool MCP: `eval_on_device`, com descrição deixando claro que executa código na página do usuário.
- Limites: código de até 16 KB e resultado de até 64 KB.

**Segurança**
- Comandos só saem da API de controle (127.0.0.1 + token). O WebSocket dos aparelhos nunca aceita comandos vindos de outro aparelho.
- Testes garantindo: sem `--allow-eval` não executa; requisição à API sem token não executa.

**Commit:** `feat: eval no aparelho com opt-in e limites`

---

## Spec 5.4: Snapshot do DOM e helpers de interação

**Escopo**
- Comando `dom_snapshot` (`selector?`, padrão `body`, `maxDepth?` padrão 6): retorna árvore compacta com tag, id, classes, texto curto (80 caracteres), atributos relevantes (`href`, `type`, `role`, `aria-label`, `disabled`), retângulo na tela e visibilidade. Limite de 64 KB.
- Comando `get_computed` (`selector`, `properties[]`): estilos computados e `getBoundingClientRect` do elemento.
- Comando `interact` (`action`: `click`, `type`, `scroll`; `selector`; `text?`): eventos sintéticos, sem precisar de `--allow-eval`, porque não executa código arbitrário.
- Tools MCP: `get_dom_snapshot`, `get_computed_styles`, `interact`.

**Limite conhecido (documentar na descrição da tool)**
- Eventos sintéticos não reproduzem gestos reais, teclado virtual nem prompts de permissão do iOS. Para isso o agente deve pedir ao usuário.

**Critérios de aceite**
- No Claude Code: o agente encontra um botão pelo snapshot, clica com `interact`, espera o erro com `wait_for_events` e lê a stack.

**Commit:** `feat: snapshot do dom, estilos computados e interações sintéticas`

---

## Spec 5.5: Fluxo ponta a ponta e release

**Escopo**
- Cenário documentado em `docs/AGENT_USAGE.md`: bug real em um app Vite que só acontece com `isSecureContext` falso ou com viewport pequeno, corrigido pelo agente do início ao fim.
- GoReleaser para gerar binários de Windows, macOS e Linux.
- README com GIF do fluxo.

**Commit:** `chore: release inicial e documentação do fluxo ponta a ponta`
