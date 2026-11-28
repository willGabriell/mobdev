package mcp

import (
	"context"
	"encoding/json"
	"errors"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/willGabriell/mobdev/internal/control"
)

type reloadIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"id do aparelho (opcional se houver só um conectado)"`
	Hard     bool   `json:"hard,omitempty" jsonschema:"limpa CacheStorage e service workers antes de recarregar"`
}

type navigateIn struct {
	Path     string `json:"path" jsonschema:"caminho relativo à origem da página, ex.: /matricula?id=3"`
	DeviceID string `json:"deviceId,omitempty" jsonschema:"id do aparelho (opcional se houver só um conectado)"`
}

// commandOut é a saída das tools de comando. Value é any (e não json.RawMessage) para o schema
// de saída aceitar qualquer valor JSON.
type commandOut struct {
	DeviceID string `json:"deviceId"`
	OK       bool   `json:"ok"`
	Value    any    `json:"value,omitempty"`
	PageURL  string `json:"pageUrl,omitempty"`
}

// runCommand executa um comando e transforma ok=false em erro da tool.
func runCommand(ctx context.Context, deviceID, name string, body any) (*commandOut, error) {
	_, c, err := current()
	if err != nil {
		return nil, err
	}
	res, err := c.Command(ctx, deviceID, name, body)
	if err != nil {
		return nil, err
	}
	if !res.OK {
		return nil, errors.New(res.Error)
	}
	out := &commandOut{DeviceID: res.DeviceID, OK: true, PageURL: res.PageURL}
	if len(res.Value) > 0 {
		if err := json.Unmarshal(res.Value, &out.Value); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Server) deviceTools(srv *sdk.Server) {
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "reload_device",
		Description: "Recarrega a página no aparelho e só retorna quando ela reconecta (novo hello).",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in reloadIn) (*sdk.CallToolResult, *commandOut, error) {
		res, err := runCommand(ctx, in.DeviceID, "reload", control.ReloadRequest{Hard: in.Hard})
		return nil, res, err
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "navigate_device",
		Description: "Navega o aparelho para um caminho da mesma origem (ex.: /matricula) e espera a página carregar.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in navigateIn) (*sdk.CallToolResult, *commandOut, error) {
		res, err := runCommand(ctx, in.DeviceID, "navigate", control.NavigateRequest{Path: in.Path})
		return nil, res, err
	})
}

type evalIn struct {
	Code           string  `json:"code" jsonschema:"JavaScript executado na página. Expressões devolvem o valor; blocos precisam de return; Promises são aguardadas. Até 16 KB."`
	DeviceID       string  `json:"deviceId,omitempty" jsonschema:"id do aparelho (opcional se houver só um conectado)"`
	TimeoutSeconds float64 `json:"timeoutSeconds,omitempty" jsonschema:"tempo máximo esperando o resultado (padrão 10, máximo 60)"`
}

func (s *Server) evalTool(srv *sdk.Server) {
	destructive := true
	sdk.AddTool(srv, &sdk.Tool{
		Name: "eval_on_device",
		Description: "ATENÇÃO: executa código JavaScript arbitrário na página real do usuário, no celular dele, com os dados e a sessão dele. " +
			"Só funciona se a sessão foi iniciada com allowEval: true. Prefira get_dom_snapshot, get_computed_styles e interact quando bastarem. " +
			"Devolve o valor serializado (até 64 KB). Falha se o CSP da página não tiver 'unsafe-eval'.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &destructive},
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in evalIn) (*sdk.CallToolResult, *commandOut, error) {
		res, err := runCommand(ctx, in.DeviceID, "eval", control.EvalRequest{Code: in.Code, TimeoutSeconds: in.TimeoutSeconds})
		return nil, res, err
	})
}

type snapshotIn struct {
	Selector string `json:"selector,omitempty" jsonschema:"seletor CSS da raiz (padrão: body)"`
	MaxDepth int    `json:"maxDepth,omitempty" jsonschema:"profundidade máxima (padrão 6)"`
	DeviceID string `json:"deviceId,omitempty" jsonschema:"id do aparelho (opcional se houver só um conectado)"`
}

type computedIn struct {
	Selector   string   `json:"selector" jsonschema:"seletor CSS do elemento"`
	Properties []string `json:"properties,omitempty" jsonschema:"propriedades CSS (padrão: display, visibility, position, width, height, margin, padding, overflow, z-index, font-size, color...)"`
	DeviceID   string   `json:"deviceId,omitempty" jsonschema:"id do aparelho (opcional se houver só um conectado)"`
}

type interactIn struct {
	Action   string `json:"action" jsonschema:"click, type ou scroll"`
	Selector string `json:"selector,omitempty" jsonschema:"seletor CSS do elemento (use o campo selector do get_dom_snapshot). Para scroll da página, omita ou use window"`
	Text     string `json:"text,omitempty" jsonschema:"texto para type; para scroll da página, pixels a rolar"`
	DeviceID string `json:"deviceId,omitempty" jsonschema:"id do aparelho (opcional se houver só um conectado)"`
}

const syntheticLimit = " Limite: eventos sintéticos não reproduzem gestos reais (pinça, swipe), teclado virtual nem prompts de " +
	"permissão do iOS; nesses casos peça ao usuário para fazer no aparelho."

func (s *Server) domTools(srv *sdk.Server) {
	ro := &sdk.ToolAnnotations{ReadOnlyHint: true}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "get_dom_snapshot",
		Description: "Árvore compacta do DOM no aparelho: tag, id, classes, texto curto, atributos relevantes, retângulo na tela, " +
			"visibilidade e um selector pronto para interact nos elementos clicáveis. Até 64 KB (a profundidade é reduzida se passar).",
		Annotations: ro,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in snapshotIn) (*sdk.CallToolResult, *commandOut, error) {
		res, err := runCommand(ctx, in.DeviceID, "dom_snapshot", control.DOMSnapshotRequest{Selector: in.Selector, MaxDepth: in.MaxDepth})
		return nil, res, err
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "get_computed_styles",
		Description: "Estilos computados e getBoundingClientRect de um elemento no aparelho, mais o viewport. Útil para bugs de layout só no mobile.",
		Annotations: ro,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in computedIn) (*sdk.CallToolResult, *commandOut, error) {
		res, err := runCommand(ctx, in.DeviceID, "get_computed", control.ComputedRequest{Selector: in.Selector, Properties: in.Properties})
		return nil, res, err
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "interact",
		Description: "Dispara eventos sintéticos no aparelho: click (pointer/mouse + click), type (preenche value e dispara input/change) " +
			"ou scroll. Não precisa de allowEval porque não executa código arbitrário." + syntheticLimit,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in interactIn) (*sdk.CallToolResult, *commandOut, error) {
		switch in.Action {
		case "click", "type", "scroll":
		default:
			return nil, nil, errors.New("action precisa ser click, type ou scroll")
		}
		res, err := runCommand(ctx, in.DeviceID, "interact", control.InteractRequest{Action: in.Action, Selector: in.Selector, Text: in.Text})
		return nil, res, err
	})
}
