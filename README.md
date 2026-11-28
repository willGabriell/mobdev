# mobdev

Depuração de aplicações web em celulares reais (iPhone e Android) a partir do seu computador, pensada para ser usada tanto por você quanto por um agente (Claude Code).

```
mobdev start 4200
```

Um comando sobe um proxy na frente do seu dev server, injeta um script de captura no HTML, abre um túnel HTTPS, mostra um QR code no terminal e passa a gravar tudo que acontece no celular (console, erros, requests com falha) num arquivo JSONL que o agente consegue ler.

## Por que existe

- Bugs "só no mobile" são difíceis de reproduzir localmente.
- No iPhone, o Web Inspector do Safari exige um Mac.
- Ferramentas de agente (Playwright MCP, Chrome DevTools MCP) usam navegadores de desktop ou emulação, nunca o WebKit de um iPhone real.

## Como este repositório está organizado

| Caminho | Conteúdo |
|---|---|
| `CLAUDE.md` | Convenções para o Claude Code seguir neste repo |
| `docs/ROADMAP.md` | Visão das sprints 0 a 7 |
| `docs/ARCHITECTURE.md` | Componentes, fluxo de dados, formato dos eventos, modelo de segurança |
| `specs/sprint-N.md` | Specs numeradas (N.1, N.2, ...) de cada sprint |

## Como usar as specs com o Claude Code

1. Abra o Claude Code na raiz do repositório.
2. Peça uma spec por vez: `implemente a spec 1.2 de specs/sprint-1.md`.
3. Revise, rode os critérios de aceite e faça um commit por spec, usando a mensagem sugerida no fim de cada uma.
4. Só avance para a próxima depois que os critérios de aceite passarem.
