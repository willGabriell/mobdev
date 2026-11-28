package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/mdp/qrterminal/v3"
	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/proxy"
)

type startOpts struct {
	targetPort int
	proxyPort  int
	foreground bool
	noColor    bool
}

func (a *app) startCmd() *cobra.Command {
	var o startOpts
	cmd := &cobra.Command{
		Use:   "start <porta-alvo>",
		Short: "Sobe o proxy na frente do dev server e começa a capturar",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := strconv.Atoi(args[0])
			if err != nil || p <= 0 || p > 65535 {
				return fmt.Errorf("porta inválida: %q", args[0])
			}
			o.targetPort = p
			if !o.foreground {
				return errNotImplemented
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			return a.runForeground(ctx, o)
		},
	}
	cmd.Flags().IntVar(&o.proxyPort, "proxy-port", 8787, "porta do proxy (escuta em 0.0.0.0)")
	cmd.Flags().BoolVar(&o.foreground, "foreground", false, "roda em primeiro plano imprimindo os logs")
	cmd.Flags().BoolVar(&o.noColor, "no-color", false, "desliga as cores")
	return cmd
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (a *app) runForeground(ctx context.Context, o startOpts) error {
	target, _ := url.Parse(fmt.Sprintf("http://localhost:%d", o.targetPort))
	key := randomHex(16)
	h := hub.New(key, nil)

	mux := http.NewServeMux()
	mux.Handle("/__mobdev/", h)
	mux.Handle("/", proxy.New(target, proxy.Options{DeviceKey: key}))

	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", o.proxyPort))
	if err != nil {
		return fmt.Errorf("não consegui abrir a porta %d do proxy: %w", o.proxyPort, err)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	urls := []string{}
	for _, ip := range localIPs() {
		urls = append(urls, fmt.Sprintf("http://%s:%d", ip, o.proxyPort))
	}
	urls = append(urls, fmt.Sprintf("http://localhost:%d", o.proxyPort))

	color := useColor(a.stdout, o.noColor)
	fmt.Fprintf(a.stdout, "mobdev: proxy em :%d -> %s\n", o.proxyPort, target)
	for _, u := range urls {
		fmt.Fprintln(a.stdout, "  "+u)
	}
	fmt.Fprintln(a.stdout, "\nEscaneie no celular (mesma rede Wi-Fi):")
	qrterminal.GenerateHalfBlock(urls[0], qrterminal.L, a.stdout)
	fmt.Fprintln(a.stdout, "\nCtrl+C para encerrar.")

	events, unsub := h.Subscribe()
	defer unsub()
	for {
		select {
		case e := <-events:
			fmt.Fprintln(a.stdout, formatEvent(e, h.DeviceName(e.DeviceID), color))
		case err := <-errc:
			if !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		case <-ctx.Done():
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(sctx)
			fmt.Fprintln(a.stderr, "mobdev: encerrado")
			return nil
		}
	}
}
