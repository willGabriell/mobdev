package cli

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/control"
)

// printCommand mostra o resultado de um comando no aparelho; ok=false vira erro (código 1).
func (a *app) printCommand(res control.CommandResponse, text string) error {
	if a.json {
		if err := json.NewEncoder(a.stdout).Encode(res); err != nil {
			return err
		}
		if !res.OK {
			return &exitError{code: 1, err: errors.New(res.Error)}
		}
		return nil
	}
	if !res.OK {
		return errors.New(res.Error)
	}
	fmt.Fprintln(a.stdout, text)
	return nil
}

func (a *app) reloadCmd() *cobra.Command {
	var device, sessionID string
	var hard bool
	cmd := &cobra.Command{
		Use:   "reload",
		Short: "Recarrega a página no aparelho e espera ela voltar",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, c, err := connect(sessionID)
			if err != nil {
				return err
			}
			res, err := c.Command(cmd.Context(), device, "reload", control.ReloadRequest{Hard: hard})
			if err != nil {
				return err
			}
			return a.printCommand(res, fmt.Sprintf("Página recarregada em %s: %s", res.DeviceID, res.PageURL))
		},
	}
	cmd.Flags().StringVar(&device, "device", "", "id do aparelho (opcional se houver só um)")
	cmd.Flags().BoolVar(&hard, "hard", false, "limpa CacheStorage e service workers antes")
	cmd.Flags().StringVar(&sessionID, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}

func (a *app) navigateCmd() *cobra.Command {
	var device, sessionID string
	cmd := &cobra.Command{
		Use:   "navigate <caminho>",
		Short: "Navega o aparelho para um caminho da mesma origem, ex.: /matricula",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, c, err := connect(sessionID)
			if err != nil {
				return err
			}
			res, err := c.Command(cmd.Context(), device, "navigate", control.NavigateRequest{Path: args[0]})
			if err != nil {
				return err
			}
			return a.printCommand(res, fmt.Sprintf("Aparelho %s em %s", res.DeviceID, res.PageURL))
		},
	}
	cmd.Flags().StringVar(&device, "device", "", "id do aparelho (opcional se houver só um)")
	cmd.Flags().StringVar(&sessionID, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}

func (a *app) evalCmd() *cobra.Command {
	var device, sessionID string
	var timeout float64
	cmd := &cobra.Command{
		Use:   "eval <código>",
		Short: "Executa JavaScript na página do aparelho (exige start com --allow-eval)",
		Long: "Executa o código na página do aparelho e devolve o valor serializado. Expressões devolvem o valor\n" +
			"(ex.: document.title); blocos precisam de return. Promises são aguardadas.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, c, err := connect(sessionID)
			if err != nil {
				return err
			}
			res, err := c.Command(cmd.Context(), device, "eval", control.EvalRequest{Code: args[0], TimeoutSeconds: timeout})
			if err != nil {
				return err
			}
			return a.printCommand(res, string(res.Value))
		},
	}
	cmd.Flags().StringVar(&device, "device", "", "id do aparelho (opcional se houver só um)")
	cmd.Flags().Float64Var(&timeout, "timeout", 10, "segundos esperando o resultado (máx. 60)")
	cmd.Flags().StringVar(&sessionID, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}
