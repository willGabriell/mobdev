package mcp

import (
	"context"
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

// runCommand executa um comando e transforma ok=false em erro da tool.
func runCommand(ctx context.Context, deviceID, name string, body any) (*control.CommandResponse, error) {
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
	return &res, nil
}

func (s *Server) deviceTools(srv *sdk.Server) {
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "reload_device",
		Description: "Recarrega a página no aparelho e só retorna quando ela reconecta (novo hello).",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in reloadIn) (*sdk.CallToolResult, *control.CommandResponse, error) {
		res, err := runCommand(ctx, in.DeviceID, "reload", control.ReloadRequest{Hard: in.Hard})
		return nil, res, err
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "navigate_device",
		Description: "Navega o aparelho para um caminho da mesma origem (ex.: /matricula) e espera a página carregar.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in navigateIn) (*sdk.CallToolResult, *control.CommandResponse, error) {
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
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in evalIn) (*sdk.CallToolResult, *control.CommandResponse, error) {
		res, err := runCommand(ctx, in.DeviceID, "eval", control.EvalRequest{Code: in.Code, TimeoutSeconds: in.TimeoutSeconds})
		return nil, res, err
	})
}
