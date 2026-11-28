// Package tunnel integra o mobdev com o cloudflared.
package tunnel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Binary é o executável do cloudflared (trocado nos testes).
var Binary = "cloudflared"

// ReadyTimeout é quanto esperamos o túnel ficar pronto.
var ReadyTimeout = 30 * time.Second

// Options configura o túnel.
type Options struct {
	// LocalURL é o endereço local exposto, ex.: http://localhost:8787.
	LocalURL string
	// Name e Hostname ativam o túnel nomeado (já criado pelo usuário).
	Name     string
	Hostname string
	// Log recebe a saída do cloudflared (opcional).
	Log io.Writer
}

// Tunnel é um processo cloudflared em execução.
type Tunnel struct {
	URL  string
	cmd  *exec.Cmd
	done chan error
}

var quickURLRe = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

// ErrNotInstalled indica que o cloudflared não está no PATH.
var ErrNotInstalled = errors.New("cloudflared não encontrado no PATH")

// InstallHint devolve a instrução de instalação para o sistema atual.
func InstallHint() string {
	switch runtime.GOOS {
	case "windows":
		return "instale com: winget install --id Cloudflare.cloudflared"
	case "darwin":
		return "instale com: brew install cloudflared"
	default:
		return "instale com: sudo apt install cloudflared (ou veja https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/)"
	}
}

func (o Options) args() []string {
	if o.Name != "" {
		return []string{"tunnel", "--no-autoupdate", "run", "--url", o.LocalURL, o.Name}
	}
	return []string{"tunnel", "--no-autoupdate", "--url", o.LocalURL}
}

// Start executa o cloudflared e espera a URL pública (rápido) ou a conexão registrada (nomeado).
// O processo morre quando ctx acaba.
func Start(ctx context.Context, o Options) (*Tunnel, error) {
	bin, err := exec.LookPath(Binary)
	if err != nil {
		return nil, fmt.Errorf("%w; %s", ErrNotInstalled, InstallHint())
	}
	if o.Name != "" && o.Hostname == "" {
		return nil, errors.New("túnel nomeado precisa de --hostname")
	}
	cmd := exec.CommandContext(ctx, bin, o.args()...)
	out, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = cmd.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t := &Tunnel{cmd: cmd, done: make(chan error, 1)}
	found := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(out)
		sent := false
		for sc.Scan() {
			line := sc.Text()
			if o.Log != nil {
				fmt.Fprintln(o.Log, "cloudflared:", line)
			}
			if sent {
				continue
			}
			if o.Name != "" && strings.Contains(line, "Registered tunnel connection") {
				found <- "https://" + o.Hostname
				sent = true
			} else if u := quickURLRe.FindString(line); o.Name == "" && u != "" {
				found <- u
				sent = true
			}
		}
		t.done <- cmd.Wait()
	}()

	select {
	case u := <-found:
		t.URL = u
		return t, nil
	case err := <-t.done:
		return nil, fmt.Errorf("cloudflared terminou antes de abrir o túnel: %v", err)
	case <-time.After(ReadyTimeout):
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("cloudflared não abriu o túnel em %s", ReadyTimeout)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Done fecha quando o processo termina, com o erro de saída.
func (t *Tunnel) Done() <-chan error { return t.done }

// Supervise mantém o túnel: se cair, chama onDown e tenta subir de novo uma vez.
func Supervise(ctx context.Context, t *Tunnel, o Options, onDown func(error), onUp func(url string)) {
	retried := false
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-t.Done():
			if ctx.Err() != nil {
				return
			}
			onDown(err)
			if retried {
				return
			}
			retried = true
			nt, err := Start(ctx, o)
			if err != nil {
				onDown(err)
				return
			}
			t = nt
			onUp(t.URL)
		}
	}
}
