package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

func (a *app) doctorCmd() *cobra.Command {
	var sessionID string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Lista os problemas de ambiente detectados nos aparelhos (HTTPS, mixed content, HMR)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, c, err := connect(sessionID)
			if err != nil {
				return err
			}
			diags, err := c.Diagnostics(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return json.NewEncoder(a.stdout).Encode(map[string]any{"diagnostics": diags})
			}
			if len(diags) == 0 {
				fmt.Fprintln(a.stdout, "Nenhum problema de ambiente detectado.")
				return nil
			}
			for _, d := range diags {
				fmt.Fprintf(a.stdout, "[%s] %s (%s)\n  %s\n  dica: %s\n\n", d.Code, d.DeviceID, d.Ts.Local().Format("15:04:05"), d.Message, d.Hint)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}
