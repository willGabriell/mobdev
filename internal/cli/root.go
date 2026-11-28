// Package cli contém os comandos cobra do mobdev.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/session"
)

// BuildInfo é preenchido pelo main com os valores do -ldflags.
type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// exitError carrega um código de saída específico.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

var errNotImplemented = errors.New("não implementado")

type app struct {
	build  BuildInfo
	json   bool
	stdout io.Writer
	stderr io.Writer
}

// Execute roda a CLI e devolve o código de saída.
func Execute(build BuildInfo) int {
	return run(build, os.Args[1:], os.Stdout, os.Stderr)
}

func run(build BuildInfo, args []string, stdout, stderr io.Writer) int {
	a := &app{build: build, stdout: stdout, stderr: stderr}
	root := a.rootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	if err == nil {
		return 0
	}
	code := 1
	var ee *exitError
	if errors.As(err, &ee) {
		code = ee.code
	}
	if a.json {
		_ = json.NewEncoder(stdout).Encode(map[string]string{"error": err.Error()})
	} else {
		fmt.Fprintln(stderr, "erro:", err)
	}
	return code
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "mobdev",
		Short:         "Depuração de apps web em celulares reais",
		SilenceUsage:  true,
		SilenceErrors: true,
		// Sessões cujo daemon morreu são encerradas antes de qualquer comando.
		PersistentPreRun: func(*cobra.Command, []string) { session.Cleanup() },
	}
	root.PersistentFlags().BoolVar(&a.json, "json", false, "saída em JSON")

	for _, name := range []string{"eval"} {
		root.AddCommand(&cobra.Command{
			Use:   name,
			Short: name + " (não implementado)",
			RunE:  func(*cobra.Command, []string) error { return errNotImplemented },
		})
	}
	root.AddCommand(a.startCmd(), a.stopCmd(), a.statusCmd(), a.logsCmd(), a.devicesCmd(), a.doctorCmd(), a.mcpCmd(), a.reloadCmd(), a.navigateCmd(), a.versionCmd(), a.devServeCmd())
	return root
}

func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Mostra versão, commit e data de build",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if a.json {
				return json.NewEncoder(a.stdout).Encode(a.build)
			}
			_, err := fmt.Fprintf(a.stdout, "mobdev %s (commit %s, %s)\n", a.build.Version, a.build.Commit, a.build.Date)
			return err
		},
	}
}
