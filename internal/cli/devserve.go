package cli

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"
)

func (a *app) devServeCmd() *cobra.Command {
	var port int
	var dir string
	cmd := &cobra.Command{
		Use:    "dev-serve",
		Short:  "Serve a página de teste (uso interno)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			addr := fmt.Sprintf("127.0.0.1:%d", port)
			fmt.Fprintf(a.stderr, "servindo %s em http://%s\n", dir, addr)
			return http.ListenAndServe(addr, http.FileServer(http.Dir(dir)))
		},
	}
	cmd.Flags().IntVar(&port, "port", 5050, "porta")
	cmd.Flags().StringVar(&dir, "dir", "testdata/site", "diretório servido")
	return cmd
}
