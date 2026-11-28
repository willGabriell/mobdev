package cli

import (
	"context"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/mcp"
	"github.com/willGabriell/mobdev/internal/session"
)

func (a *app) mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Servidor MCP via stdio (claude mcp add mobdev -- mobdev mcp)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			return mcp.Run(ctx, a.mcpOptions())
		},
	}
}

func (a *app) mcpOptions() mcp.Options {
	return mcp.Options{Version: a.build.Version, Start: mcpStart}
}

// mcpStart reaproveita a sessão da porta ou sobe uma nova em background.
func mcpStart(_ context.Context, req mcp.StartRequest) (*session.Session, bool, error) {
	if s := session.FindByPort(req.Port); s != nil {
		return s, true, checkReuse(s, req.AllowEval)
	}
	s, err := spawnSession(startOpts{targetPort: req.Port, proxyPort: defaultProxyPort, tunnel: req.Tunnel, allowEval: req.AllowEval})
	return s, false, err
}
