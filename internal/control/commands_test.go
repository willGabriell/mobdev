package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/willGabriell/mobdev/internal/store"
)

// fakeDevice conecta no hub e responde aos comandos com reply(name) (vazio = não responde).
func fakeDevice(t *testing.T, e *env, id string, reply func(name string, payload json.RawMessage) []string) {
	t.Helper()
	hs := httptest.NewServer(e.hub)
	t.Cleanup(hs.Close)
	ctx := context.Background()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/__mobdev/ws?k=KEY&d="+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello","extra":{"userAgent":"x"}}`))
	go func() {
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m struct {
				Type, ID, Name string
				Payload        json.RawMessage
			}
			json.Unmarshal(data, &m)
			for _, r := range reply(m.Name, m.Payload) {
				c.Write(ctx, websocket.MessageText, []byte(strings.ReplaceAll(r, "ID", m.ID)))
			}
		}
	}()
	for i := 0; i < 100; i++ {
		if _, err := e.hub.ResolveDevice(id); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("aparelho não conectou")
}

func TestReloadWaitsForHello(t *testing.T) {
	e := setup(t)
	fakeDevice(t, e, "d_1", func(name string, payload json.RawMessage) []string {
		switch name {
		case "reload":
			return []string{`{"type":"command_result","id":"ID","ok":true,"value":{"reloading":true}}`,
				`{"type":"hello","pageUrl":"http://x/depois","extra":{"userAgent":"x"}}`}
		case "navigate":
			return []string{`{"type":"command_result","id":"ID","ok":false,"error":"caminho fora da origem da página"}`}
		}
		return nil
	})
	ctx := context.Background()
	res, err := e.cli.Command(ctx, "", "reload", ReloadRequest{})
	if err != nil || !res.OK || res.PageURL != "http://x/depois" || res.DeviceID != "d_1" {
		t.Fatalf("reload: %+v %v", res, err)
	}
	res, err = e.cli.Command(ctx, "d_1", "navigate", NavigateRequest{Path: "/a"})
	if err != nil || res.OK || res.Error != "caminho fora da origem da página" {
		t.Fatalf("navigate ok=false: %+v %v", res, err)
	}
	if _, err := e.cli.Command(ctx, "", "navigate", NavigateRequest{Path: "//evil.com"}); err == nil {
		t.Fatal("path absoluto aceito")
	}
	if _, err := e.cli.Command(ctx, "d_x", "reload", ReloadRequest{}); err == nil || !strings.Contains(err.Error(), "não conectado") {
		t.Fatalf("aparelho inexistente: %v", err)
	}
	// Comando e resultado ficam no JSONL.
	evs, _ := e.st.Read(storeQueryTypes("command", "command_result"))
	if len(evs) < 4 {
		t.Fatalf("auditoria: %d eventos", len(evs))
	}
}

func storeQueryTypes(types ...string) store.Query { return store.Query{Types: types} }

func TestEvalOptIn(t *testing.T) {
	e := setup(t)
	received := make(chan string, 10)
	fakeDevice(t, e, "d_1", func(name string, payload json.RawMessage) []string {
		received <- name
		return []string{`{"type":"command_result","id":"ID","ok":true,"value":42}`}
	})
	ctx := context.Background()

	// Sem --allow-eval: 403 e nada chega ao aparelho.
	_, err := e.cli.Command(ctx, "", "eval", EvalRequest{Code: "1+1"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden || !strings.Contains(apiErr.Message, "--allow-eval") {
		t.Fatalf("sem allow-eval: %v", err)
	}

	// Sem token: 401, mesmo com eval liberado.
	srvEval := &Server{Token: "TOKEN", Store: e.st, Hub: e.hub, StartedAt: time.Now(), AllowEval: true}
	hs := httptest.NewServer(srvEval.Handler())
	defer hs.Close()
	resp, err := http.Post(hs.URL+"/devices/_/eval", "application/json", strings.NewReader(`{"code":"1"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", resp.StatusCode)
	}
	select {
	case n := <-received:
		t.Fatalf("aparelho recebeu %q sem autorização", n)
	default:
	}

	ok := &Client{BaseURL: hs.URL, Token: "TOKEN", HTTP: hs.Client()}
	res, err := ok.Command(ctx, "", "eval", EvalRequest{Code: "6*7"})
	if err != nil || !res.OK || string(res.Value) != "42" {
		t.Fatalf("eval liberado: %+v %v", res, err)
	}
	if _, err := ok.Command(ctx, "", "eval", EvalRequest{Code: strings.Repeat("x", MaxEvalCode+1)}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("código grande: %v", err)
	}
}
