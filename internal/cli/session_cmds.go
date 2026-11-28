package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/control"
	"github.com/willGabriell/mobdev/internal/session"
)

// Códigos de saída documentados em docs/AGENT_USAGE.md.
const (
	exitNoSession = 2
)

// connect devolve a sessão (atual ou por id) e um cliente da API de controle.
func connect(id string) (*session.Session, *control.Client, error) {
	s, err := session.Get(id)
	if err != nil {
		return nil, nil, &exitError{code: exitNoSession, err: err}
	}
	return s, control.NewClient(s.ControlPort, s.ControlToken), nil
}

func (a *app) stopCmd() *cobra.Command {
	var id string
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Encerra a sessão atual (ou --session <id>)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, c, err := connect(id)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
			defer cancel()
			if err := c.Shutdown(ctx); err == nil {
				for i := 0; i < 50 && s.Alive(); i++ {
					time.Sleep(100 * time.Millisecond)
				}
			}
			if s.Alive() {
				if err := s.Kill(); err != nil {
					return fmt.Errorf("não consegui encerrar o processo %d: %w", s.PID, err)
				}
			}
			s.End()
			if a.json {
				return json.NewEncoder(a.stdout).Encode(map[string]any{"stopped": s.ID})
			}
			fmt.Fprintf(a.stdout, "Sessão %s encerrada.\n", s.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&id, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}

// statusResult é a saída do status.
type statusResult struct {
	Active  bool            `json:"active"`
	Session *sessionInfo    `json:"session,omitempty"`
	Runtime *control.Status `json:"runtime,omitempty"`
}

type sessionInfo struct {
	ID         string    `json:"id"`
	PID        int       `json:"pid"`
	TargetPort int       `json:"targetPort"`
	ProxyPort  int       `json:"proxyPort"`
	LocalURLs  []string  `json:"localUrls"`
	PublicURL  string    `json:"publicUrl"`
	EventsPath string    `json:"eventsPath"`
	StartedAt  time.Time `json:"startedAt"`
}

func infoOf(s *session.Session) *sessionInfo {
	return &sessionInfo{
		ID: s.ID, PID: s.PID, TargetPort: s.TargetPort, ProxyPort: s.ProxyPort,
		LocalURLs: s.LocalURLs, PublicURL: s.PublicURL, EventsPath: s.EventsPath, StartedAt: s.StartedAt,
	}
}

func (a *app) statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Mostra a sessão ativa, uptime, aparelhos e total de eventos",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, c, err := connect("")
			var ee *exitError
			if errors.As(err, &ee) && ee.code == exitNoSession {
				if a.json {
					return json.NewEncoder(a.stdout).Encode(statusResult{Active: false})
				}
				fmt.Fprintln(a.stdout, "Nenhuma sessão ativa.")
				return nil
			}
			if err != nil {
				return err
			}
			st, err := c.Status(cmd.Context())
			if err != nil {
				return err
			}
			res := statusResult{Active: true, Session: infoOf(s), Runtime: &st}
			if a.json {
				return json.NewEncoder(a.stdout).Encode(res)
			}
			fmt.Fprintf(a.stdout, "Sessão %s (pid %d)\n", s.ID, s.PID)
			fmt.Fprintf(a.stdout, "  alvo:      localhost:%d\n  proxy:     :%d\n", s.TargetPort, s.ProxyPort)
			if s.PublicURL != "" {
				fmt.Fprintf(a.stdout, "  pública:   %s\n", s.PublicURL)
			}
			fmt.Fprintf(a.stdout, "  uptime:    %s\n", (time.Duration(st.UptimeSeconds) * time.Second).String())
			fmt.Fprintf(a.stdout, "  aparelhos: %d conectados (%d vistos)\n", st.DevicesConnected, st.DevicesTotal)
			fmt.Fprintf(a.stdout, "  eventos:   %d (%s)\n", st.TotalEvents, s.EventsPath)
			return nil
		},
	}
}
