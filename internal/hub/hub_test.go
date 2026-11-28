package hub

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

func newHub(t *testing.T) (*Hub, *httptest.Server) {
	t.Helper()
	h := New("KEY", nil)
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return h, s
}

func dial(t *testing.T, s *httptest.Server, key, dev string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u := "ws" + strings.TrimPrefix(s.URL, "http") + "/__mobdev/ws?k=" + key + "&d=" + dev
	return websocket.Dial(ctx, u, nil)
}

func next(t *testing.T, ch <-chan store.Event) store.Event {
	t.Helper()
	select {
	case e := <-ch:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("timeout esperando evento")
		return store.Event{}
	}
}

func TestInvalidKeyRejected(t *testing.T) {
	_, s := newHub(t)
	_, resp, err := dial(t, s, "errada", "d_1")
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("esperava 401, resp %v err %v", resp, err)
	}
}

func TestAgentJSServed(t *testing.T) {
	_, s := newHub(t)
	resp, err := http.Get(s.URL + "/__mobdev/agent.js")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d cache %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
}

func TestEventsSeqAndDisconnect(t *testing.T) {
	h, s := newHub(t)
	ch, cancel := h.Subscribe()
	defer cancel()

	c, _, err := dial(t, s, "KEY", "d_1")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello","ts":"2026-01-01T00:00:00Z","extra":{"userAgent":"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1","isSecureContext":true}}`))
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"console","level":"error","message":"boom","args":["boom"]}`))
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"command","id":"x"}`)) // descartado
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"console","level":"log","message":"dois"}`))

	e1, e2, e3 := next(t, ch), next(t, ch), next(t, ch)
	if e1.Type != "hello" || e2.Message != "boom" || e3.Message != "dois" {
		t.Fatalf("ordem errada: %v %v %v", e1.Type, e2.Message, e3.Message)
	}
	if e1.Seq != 1 || e2.Seq != 2 || e3.Seq != 3 {
		t.Fatalf("seq: %d %d %d", e1.Seq, e2.Seq, e3.Seq)
	}
	if e1.Extra["clientTs"] != "2026-01-01T00:00:00Z" || e2.DeviceID != "d_1" {
		t.Fatalf("clientTs/deviceId: %v %v", e1.Extra, e2.DeviceID)
	}
	devs := h.Devices()
	if len(devs) != 1 || devs[0].Name != "iPhone Safari" || !devs[0].Connected || !devs[0].IsSecureContext {
		t.Fatalf("devices: %+v", devs)
	}

	c.Close(websocket.StatusNormalClosure, "")
	if e := next(t, ch); e.Type != "disconnect" || e.DeviceID != "d_1" || e.Seq != 4 {
		t.Fatalf("esperava disconnect, veio %+v", e)
	}
	if h.Devices()[0].Connected {
		t.Fatal("aparelho ainda conectado")
	}
}

func TestShortName(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/120.0 Mobile/15E148 Safari/604.1": "iPhone Chrome",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36":                      "Android Chrome",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36":                            "Desktop Chrome",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15":                     "Desktop Safari",
	}
	for ua, want := range cases {
		if got := ShortName(ua); got != want {
			t.Errorf("%q -> %q, want %q", ua, got, want)
		}
	}
}

func TestDiagnostics(t *testing.T) {
	h, s := newHub(t)
	ch, cancel := h.Subscribe()
	defer cancel()
	c, _, err := dial(t, s, "KEY", "d_1")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	send := func(m string) { c.Write(ctx, websocket.MessageText, []byte(m)) }
	send(`{"type":"hello","pageUrl":"http://192.168.0.12:8787/","extra":{"userAgent":"x","isSecureContext":false}}`)
	send(`{"type":"hello","pageUrl":"http://192.168.0.12:8787/","extra":{"userAgent":"x","isSecureContext":false}}`) // não duplica
	send(`{"type":"network","level":"error","pageUrl":"https://a.trycloudflare.com/","extra":{"url":"http://api.exemplo.com/x"}}`)
	send(`{"type":"console","level":"error","message":"[vite] failed to connect to websocket."}`)

	var codes []string
	for len(codes) < 3 {
		if e := next(t, ch); e.Type == "diagnostic" {
			codes = append(codes, e.Extra["code"].(string))
		}
	}
	if codes[0] != "insecure_context" || codes[1] != "mixed_content" || codes[2] != "hmr_failed" {
		t.Fatalf("codes %v", codes)
	}
	if d := h.Diagnostics(); len(d) != 3 || d[0].Code != "insecure_context" || d[0].Seq == 0 || d[0].Hint == "" {
		t.Fatalf("diagnostics %+v", d)
	}
}

// fakeAgent responde aos comandos como o agent.js faria.
func fakeAgent(t *testing.T, c *websocket.Conn, respond func(name string) string) {
	go func() {
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var m struct{ Type, ID, Name string }
			json.Unmarshal(data, &m)
			if m.Type != "command" {
				continue
			}
			if r := respond(m.Name); r != "" {
				c.Write(context.Background(), websocket.MessageText, []byte(strings.ReplaceAll(r, "ID", m.ID)))
			}
		}
	}()
}

func TestSendCommand(t *testing.T) {
	h, s := newHub(t)
	ctx := context.Background()
	if _, err := h.SendCommand(ctx, "", "ping", nil, time.Second); !errors.Is(err, ErrNoDevice) {
		t.Fatalf("sem aparelho: %v", err)
	}
	c, _, err := dial(t, s, "KEY", "d_1")
	if err != nil {
		t.Fatal(err)
	}
	fakeAgent(t, c, func(name string) string {
		switch name {
		case "ping":
			return `{"type":"command_result","id":"ID","ok":true,"value":"pong"}`
		case "quebra":
			return `{"type":"command_result","id":"ID","ok":false,"error":"falhou"}`
		}
		return "" // não responde
	})
	waitConnected(t, h, "d_1")

	r, err := h.SendCommand(ctx, "", "ping", nil, 2*time.Second)
	if err != nil || !r.OK || string(r.Value) != `"pong"` || r.Seq == 0 {
		t.Fatalf("ping: %+v %v", r, err)
	}
	if r, err := h.SendCommand(ctx, "d_1", "quebra", nil, 2*time.Second); err != nil || r.OK || r.Error != "falhou" {
		t.Fatalf("quebra: %+v %v", r, err)
	}
	if _, err := h.SendCommand(ctx, "", "mudo", nil, 200*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout: %v", err)
	}

	// Resultado forjado para um id que não foi enviado é ignorado.
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"command_result","id":"c_inventado","ok":true}`))

	done := make(chan error, 1)
	go func() {
		_, err := h.SendCommand(ctx, "", "mudo", nil, 5*time.Second)
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	c.Close(websocket.StatusNormalClosure, "")
	select {
	case err := <-done:
		if !errors.Is(err, ErrDeviceGone) {
			t.Fatalf("desconexão: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("desconexão não encerrou o comando")
	}
}

func TestResolveDeviceAmbiguous(t *testing.T) {
	h, s := newHub(t)
	for _, id := range []string{"d_1", "d_2"} {
		if _, _, err := dial(t, s, "KEY", id); err != nil {
			t.Fatal(err)
		}
		waitConnected(t, h, id)
	}
	if _, err := h.ResolveDevice(""); err == nil || !strings.Contains(err.Error(), "2 aparelhos") {
		t.Fatalf("esperava ambiguidade: %v", err)
	}
	if id, err := h.ResolveDevice("d_2"); err != nil || id != "d_2" {
		t.Fatal(err)
	}
}

func waitConnected(t *testing.T, h *Hub, id string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if _, err := h.ResolveDevice(id); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s não conectou", id)
}
