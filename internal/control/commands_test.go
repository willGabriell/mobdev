package control

import (
	"context"
	"encoding/json"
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
