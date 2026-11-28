// Package mcp expõe o mobdev como servidor MCP (stdio) para agentes como o Claude Code.
package mcp

import (
	"context"
	"errors"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/willGabriell/mobdev/internal/control"
	"github.com/willGabriell/mobdev/internal/session"
)

// Instructions resume o fluxo recomendado para o agente.
const Instructions = `mobdev captura console, erros e rede de uma página aberta num celular real.
Fluxo: 1) start_session com a porta do dev server e repasse ao usuário a URL para abrir no celular;
2) list_devices para confirmar que o aparelho conectou; 3) guarde o lastSeq de get_status, peça ao usuário para reproduzir o bug
e chame wait_for_events (ou get_logs com since) para ver só o que é novo; 4) get_last_error traz a stack completa com contexto;
5) corrija o código e repita a verificação a partir do último nextCursor; 6) stop_session ao terminar.`

// StartFunc sobe (ou reaproveita) uma sessão em background para a porta do dev server.
type StartFunc func(ctx context.Context, req StartRequest) (s *session.Session, reused bool, err error)

// StartRequest são os parâmetros de start_session.
type StartRequest struct {
	Port      int
	Tunnel    bool
	AllowEval bool
}

// Options configura o servidor.
type Options struct {
	Version string
	Start   StartFunc
}

// Server guarda as dependências das tools.
type Server struct {
	opts Options
}

// New cria o servidor MCP com todas as tools registradas.
func New(opts Options) *sdk.Server {
	s := &Server{opts: opts}
	srv := sdk.NewServer(&sdk.Implementation{Name: "mobdev", Version: opts.Version}, &sdk.ServerOptions{
		Instructions: Instructions,
	})
	s.register(srv)
	return srv
}

func (s *Server) register(srv *sdk.Server) {
	s.sessionTools(srv)
	s.readTools(srv)
	s.deviceTools(srv)
	s.evalTool(srv)
	s.domTools(srv)
}

// errNoSession é devolvido pelas tools que precisam de uma sessão ativa.
var errNoSession = errors.New("nenhuma sessão ativa: chame start_session com a porta do dev server")

// current resolve a sessão ativa a cada chamada (ela pode ter sido criada depois do servidor subir).
func current() (*session.Session, *control.Client, error) {
	s, err := session.Current()
	if err != nil || !s.Alive() {
		return nil, nil, errNoSession
	}
	return s, control.NewClient(s.ControlPort, s.ControlToken), nil
}

// Run atende o protocolo MCP via stdio até ctx acabar.
func Run(ctx context.Context, opts Options) error {
	return New(opts).Run(ctx, &sdk.StdioTransport{})
}
