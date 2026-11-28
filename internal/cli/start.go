package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/mdp/qrterminal/v3"
	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/control"
	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/proxy"
	"github.com/willGabriell/mobdev/internal/session"
	"github.com/willGabriell/mobdev/internal/store"
	"github.com/willGabriell/mobdev/internal/tunnel"
)

const defaultProxyPort = 8787

type startOpts struct {
	targetPort   int
	proxyPort    int
	proxyPortSet bool
	foreground   bool
	daemon       bool
	sessionID    string
	noColor      bool
	tunnel       bool
	tunnelName   string
	hostname     string
	keepCSP      bool
	allowEval    bool
}

// startResult é a saída do start (texto e --json).
type startResult struct {
	ID         string   `json:"id"`
	Reused     bool     `json:"reused"`
	TargetPort int      `json:"targetPort"`
	ProxyPort  int      `json:"proxyPort"`
	LocalURLs  []string `json:"localUrls"`
	PublicURL  string   `json:"publicUrl"`
	EventsPath string   `json:"eventsPath"`
}

func resultOf(s *session.Session, reused bool) startResult {
	return startResult{
		ID: s.ID, Reused: reused, TargetPort: s.TargetPort, ProxyPort: s.ProxyPort,
		LocalURLs: s.LocalURLs, PublicURL: s.PublicURL, EventsPath: s.EventsPath,
	}
}

func (a *app) startCmd() *cobra.Command {
	var o startOpts
	cmd := &cobra.Command{
		Use:   "start [porta-alvo]",
		Short: "Sobe o proxy na frente do dev server e começa a capturar",
		Long:  "Sobe o proxy na frente do dev server. Sem porta, usa a do mobdev.yaml do diretório atual.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !o.daemon {
				if err := applyConfig(cmd, &o, configFile); err != nil {
					return err
				}
			}
			if len(args) == 1 {
				p, err := strconv.Atoi(args[0])
				if err != nil || p <= 0 || p > 65535 {
					return fmt.Errorf("porta inválida: %q", args[0])
				}
				o.targetPort = p
			}
			if o.targetPort == 0 {
				return errors.New("informe a porta do dev server (ou `port` no mobdev.yaml)")
			}
			o.proxyPortSet = o.proxyPortSet || cmd.Flags().Changed("proxy-port")

			if o.daemon {
				ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
				defer stop()
				return a.runSession(ctx, o)
			}
			if s := session.FindByPort(o.targetPort); s != nil {
				if err := checkReuse(s, o.allowEval); err != nil {
					return err
				}
				if o.foreground {
					return fmt.Errorf("já existe a sessão %s para a porta %d; rode `mobdev stop` antes", s.ID, s.TargetPort)
				}
				return a.printStart(resultOf(s, true))
			}
			if o.foreground {
				ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
				defer stop()
				return a.runSession(ctx, o)
			}
			return a.startBackground(o)
		},
	}
	cmd.Flags().IntVar(&o.proxyPort, "proxy-port", defaultProxyPort, "porta do proxy (escuta em 0.0.0.0)")
	cmd.Flags().BoolVar(&o.foreground, "foreground", false, "roda em primeiro plano imprimindo os logs")
	cmd.Flags().BoolVar(&o.noColor, "no-color", false, "desliga as cores")
	cmd.Flags().BoolVar(&o.tunnel, "tunnel", false, "abre um túnel HTTPS com o cloudflared")
	cmd.Flags().StringVar(&o.tunnelName, "tunnel-name", "", "usa um túnel nomeado já criado (cloudflared tunnel run)")
	cmd.Flags().StringVar(&o.hostname, "hostname", "", "hostname fixo do túnel nomeado, ex.: dev.seudominio.com")
	cmd.Flags().BoolVar(&o.keepCSP, "keep-csp", false, "não altera o Content-Security-Policy das páginas")
	cmd.Flags().BoolVar(&o.allowEval, "allow-eval", false, "permite executar JavaScript arbitrário no aparelho (mobdev eval)")
	cmd.Flags().BoolVar(&o.daemon, "daemon", false, "uso interno")
	cmd.Flags().StringVar(&o.sessionID, "session-id", "", "uso interno")
	_ = cmd.Flags().MarkHidden("daemon")
	_ = cmd.Flags().MarkHidden("session-id")
	return cmd
}

// daemonArgs monta os argumentos para o processo em background.
func daemonArgs(o startOpts) []string {
	args := []string{"start", strconv.Itoa(o.targetPort), "--daemon", "--session-id", o.sessionID}
	if o.proxyPortSet {
		args = append(args, "--proxy-port", strconv.Itoa(o.proxyPort))
	}
	if o.tunnel {
		args = append(args, "--tunnel")
	}
	if o.tunnelName != "" {
		args = append(args, "--tunnel-name", o.tunnelName, "--hostname", o.hostname)
	}
	if o.keepCSP {
		args = append(args, "--keep-csp")
	}
	if o.allowEval {
		args = append(args, "--allow-eval")
	}
	return args
}

func (a *app) startBackground(o startOpts) error {
	s, err := spawnSession(o)
	if err != nil {
		return err
	}
	return a.printStart(resultOf(s, false))
}

// spawnSession re-executa o próprio binário como daemon e espera a sessão ficar pronta.
func spawnSession(o startOpts) (*session.Session, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	o.sessionID = session.NewID()
	return session.StartBackground(exe, daemonArgs(o), o.sessionID, 45*time.Second)
}

func (a *app) printStart(r startResult) error {
	if a.json {
		return json.NewEncoder(a.stdout).Encode(r)
	}
	if r.Reused {
		fmt.Fprintf(a.stdout, "Sessão %s já ativa para a porta %d (reutilizada).\n", r.ID, r.TargetPort)
	} else {
		fmt.Fprintf(a.stdout, "Sessão %s iniciada: proxy :%d -> localhost:%d\n", r.ID, r.ProxyPort, r.TargetPort)
	}
	a.printURLs(r)
	fmt.Fprintf(a.stdout, "Eventos: %s\n", r.EventsPath)
	return nil
}

func (a *app) printURLs(r startResult) {
	qr := ""
	if r.PublicURL != "" {
		fmt.Fprintln(a.stdout, "URL pública: "+r.PublicURL)
		qr = r.PublicURL
	}
	fmt.Fprintln(a.stdout, "URLs locais:")
	for _, u := range r.LocalURLs {
		fmt.Fprintln(a.stdout, "  "+u)
	}
	if qr == "" && len(r.LocalURLs) > 0 {
		qr = r.LocalURLs[0]
	}
	if qr != "" {
		fmt.Fprintln(a.stdout, "\nEscaneie no celular:")
		qrterminal.GenerateHalfBlock(qr, qrterminal.L, a.stdout)
	}
}

// listenProxy abre a porta do proxy. Sem porta explícita, tenta as seguintes se a padrão estiver ocupada.
func listenProxy(o startOpts) (net.Listener, error) {
	tries := 1
	if !o.proxyPortSet {
		tries = 10
	}
	var err error
	for i := 0; i < tries; i++ {
		var ln net.Listener
		if ln, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", o.proxyPort+i)); err == nil {
			return ln, nil
		}
	}
	return nil, fmt.Errorf("não consegui abrir a porta %d do proxy: %w", o.proxyPort, err)
}

// runSession roda a sessão no processo atual (foreground ou daemon) até ctx acabar.
func (a *app) runSession(ctx context.Context, o startOpts) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	id := o.sessionID
	if id == "" {
		id = session.NewID()
	}
	if err := os.MkdirAll(session.Dir(id), 0o700); err != nil {
		return err
	}
	eventsPath := filepath.Join(session.Dir(id), "events.jsonl")
	st, err := store.Open(eventsPath)
	if err != nil {
		return err
	}
	defer st.Close()

	key := session.RandomHex(16)
	h := hub.New(key, func(e store.Event) {
		if err := st.Append(e); err != nil {
			fmt.Fprintln(a.stderr, "mobdev: falha ao gravar evento:", err)
		}
	})
	h.SetSeq(st.LastSeq())

	target, _ := url.Parse(fmt.Sprintf("http://localhost:%d", o.targetPort))
	mux := http.NewServeMux()
	mux.Handle("/__mobdev/", h)
	mux.Handle("/", proxy.New(target, proxy.Options{DeviceKey: key, KeepCSP: o.keepCSP}))
	pln, err := listenProxy(o)
	if err != nil {
		return err
	}
	proxyPort := pln.Addr().(*net.TCPAddr).Port

	cln, err := control.Listen()
	if err != nil {
		return err
	}
	token := session.RandomHex(32)
	started := time.Now().UTC()
	ctrl := &control.Server{Token: token, Store: st, Hub: h, StartedAt: started, Shutdown: cancel, AllowEval: o.allowEval}

	srvs := []*http.Server{
		{Handler: mux, ReadHeaderTimeout: 10 * time.Second},
		{Handler: ctrl.Handler(), ReadHeaderTimeout: 10 * time.Second},
	}
	errc := make(chan error, 2)
	go func() { errc <- srvs[0].Serve(pln) }()
	go func() { errc <- srvs[1].Serve(cln) }()
	defer func() {
		sctx, c := context.WithTimeout(context.Background(), 2*time.Second)
		defer c()
		for _, s := range srvs {
			_ = s.Shutdown(sctx)
		}
	}()

	var urls []string
	for _, ip := range localIPs() {
		urls = append(urls, fmt.Sprintf("http://%s:%d", ip, proxyPort))
	}
	urls = append(urls, fmt.Sprintf("http://localhost:%d", proxyPort))

	sess := &session.Session{
		ID: id, PID: os.Getpid(), TargetPort: o.targetPort, ProxyPort: proxyPort,
		LocalURLs: urls, ControlPort: cln.Addr().(*net.TCPAddr).Port, ControlToken: token,
		DeviceKey: key, StartedAt: started, EventsPath: eventsPath, AllowEval: o.allowEval,
	}
	if o.tunnel || o.tunnelName != "" {
		if err := a.startTunnel(ctx, o, sess, h); err != nil {
			return err
		}
	}
	if err := sess.Save(); err != nil {
		return err
	}
	defer sess.End()
	if err := session.SetCurrent(id); err != nil {
		return err
	}
	fmt.Fprintf(a.stderr, "mobdev: sessão %s pronta (proxy :%d, controle 127.0.0.1:%d)\n", id, proxyPort, sess.ControlPort)

	var events <-chan store.Event
	color := false
	if !o.daemon {
		color = useColor(a.stdout, o.noColor)
		r := resultOf(sess, false)
		fmt.Fprintf(a.stdout, "mobdev: sessão %s, proxy :%d -> %s\n", id, proxyPort, target)
		a.printURLs(r)
		fmt.Fprintln(a.stdout, "\nCtrl+C para encerrar.")
		ch, unsub := h.Subscribe()
		defer unsub()
		events = ch
	}

	for {
		select {
		case e := <-events:
			fmt.Fprintln(a.stdout, formatEvent(e, h.DeviceName(e.DeviceID), color))
		case err := <-errc:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		case <-ctx.Done():
			fmt.Fprintln(a.stderr, "mobdev: sessão encerrada")
			return nil
		}
	}
}

// startTunnel abre o túnel, grava a URL pública na sessão e supervisiona quedas.
func (a *app) startTunnel(ctx context.Context, o startOpts, sess *session.Session, h *hub.Hub) error {
	logw := io.Discard
	if o.daemon {
		logw = a.stderr
	}
	topts := tunnel.Options{
		LocalURL: fmt.Sprintf("http://localhost:%d", sess.ProxyPort),
		Name:     o.tunnelName,
		Hostname: o.hostname,
		Log:      logw,
	}
	tn, err := tunnel.Start(ctx, topts)
	if err != nil {
		return err
	}
	sess.PublicURL = tn.URL
	go tunnel.Supervise(ctx, tn, topts,
		func(err error) {
			h.Publish(store.Event{Type: "tunnel_down", Level: "warn", Message: fmt.Sprintf("túnel caiu: %v", err)})
		},
		func(u string) {
			sess.PublicURL = u
			_ = sess.Save()
			h.Publish(store.Event{Type: "tunnel_up", Level: "info", Message: "túnel de volta: " + u, Extra: map[string]any{"url": u}})
		})
	return nil
}

// checkReuse impede reaproveitar uma sessão sem eval quando o eval foi pedido.
func checkReuse(s *session.Session, allowEval bool) error {
	if allowEval && !s.AllowEval {
		return fmt.Errorf("a sessão %s da porta %d foi iniciada sem --allow-eval; rode `mobdev stop` e inicie de novo com --allow-eval", s.ID, s.TargetPort)
	}
	return nil
}
