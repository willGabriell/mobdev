package tunnel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// O próprio binário de teste faz o papel do cloudflared quando FAKE_CLOUDFLARED está definido.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_CLOUDFLARED") {
	case "quick":
		fmt.Fprintln(os.Stderr, "INF Requesting new quick Tunnel on trycloudflare.com...")
		fmt.Fprintln(os.Stderr, "INF |  https://brave-fox-123.trycloudflare.com  |")
		if strings.Contains(strings.Join(os.Args, " "), "--url http://localhost:8787") {
			time.Sleep(time.Hour)
		}
		os.Exit(3)
	case "named":
		fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0")
		time.Sleep(time.Hour)
	case "crash":
		fmt.Fprintln(os.Stderr, "ERR failed")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func fake(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := Binary
	Binary = exe
	t.Setenv("FAKE_CLOUDFLARED", mode)
	t.Cleanup(func() { Binary = old })
}

func TestQuickTunnelURL(t *testing.T) {
	fake(t, "quick")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tn, err := Start(ctx, Options{LocalURL: "http://localhost:8787"})
	if err != nil {
		t.Fatal(err)
	}
	if tn.URL != "https://brave-fox-123.trycloudflare.com" {
		t.Fatalf("url %q", tn.URL)
	}
	cancel()
	select {
	case <-tn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("processo não terminou com o contexto")
	}
}

func TestNamedTunnel(t *testing.T) {
	fake(t, "named")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tn, err := Start(ctx, Options{LocalURL: "http://localhost:8787", Name: "dev", Hostname: "dev.exemplo.com"})
	if err != nil || tn.URL != "https://dev.exemplo.com" {
		t.Fatalf("url %v err %v", tn, err)
	}
}

func TestCrashAndNotInstalled(t *testing.T) {
	fake(t, "crash")
	if _, err := Start(context.Background(), Options{LocalURL: "http://localhost:1"}); err == nil {
		t.Fatal("esperava erro")
	}
	Binary = "cloudflared-que-nao-existe"
	if _, err := Start(context.Background(), Options{}); !errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "instale") {
		t.Fatalf("err %v", err)
	}
}

func TestSuperviseRestartsOnce(t *testing.T) {
	fake(t, "quick")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// LocalURL diferente faz o processo falso sair logo depois de imprimir a URL.
	o := Options{LocalURL: "http://localhost:9999"}
	tn, err := Start(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	downs, ups := 0, 0
	done := make(chan struct{})
	go func() {
		Supervise(ctx, tn, o, func(error) { downs++ }, func(string) { ups++ })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Supervise não terminou")
	}
	if downs != 2 || ups != 1 {
		t.Fatalf("downs %d ups %d", downs, ups)
	}
}
