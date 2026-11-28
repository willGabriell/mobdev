package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/willGabriell/mobdev/internal/mcp"
	"github.com/willGabriell/mobdev/internal/session"
)

// harness sobe uma sessão real em processo na frente da página de teste.
type harness struct {
	t     *testing.T
	sess  *session.Session
	done  chan error
	mcpCS *sdk.ClientSession
}

func newHarness(t *testing.T, o startOpts) *harness {
	t.Helper()
	t.Setenv("MOBDEV_HOME", t.TempDir())
	site := httptest.NewServer(http.FileServer(http.Dir("../../testdata/site")))
	t.Cleanup(site.Close)
	u, _ := url.Parse(site.URL)
	port, _ := strconv.Atoi(u.Port())

	o.targetPort = port
	o.daemon = true
	o.proxyPortSet = true // porta 0 = aleatória
	o.sessionID = session.NewID()
	a := &app{stdout: io.Discard, stderr: io.Discard}
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{t: t, done: make(chan error, 1)}
	go func() { h.done <- a.runSession(ctx, o) }()
	t.Cleanup(func() {
		cancel()
		<-h.done
	})

	deadline := time.Now().Add(10 * time.Second)
	for {
		if s, err := session.Load(o.sessionID); err == nil && s.Alive() {
			h.sess = s
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sessão não ficou pronta")
		}
		time.Sleep(50 * time.Millisecond)
	}

	srv := mcp.New(mcp.Options{Version: "test", Start: mcpStart})
	st, ct := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "teste", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	h.mcpCS = cs
	return h
}

// call chama a tool e decodifica a saída estruturada em out.
func (h *harness) call(name string, args map[string]any, out any) *sdk.CallToolResult {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := h.mcpCS.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		h.t.Fatalf("%s: %v", name, err)
	}
	if out != nil && !res.IsError {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			h.t.Fatalf("%s: %v", name, err)
		}
	}
	return res
}

func errText(res *sdk.CallToolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	if tc, ok := res.Content[0].(*sdk.TextContent); ok {
		return tc.Text
	}
	return ""
}

// fakeDevice conecta como se fosse o agent.js num iPhone.
func (h *harness) fakeDevice(id string) *websocket.Conn {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u := fmt.Sprintf("ws://127.0.0.1:%d/__mobdev/ws?k=%s&d=%s", h.sess.ProxyPort, h.sess.DeviceKey, id)
	c, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { c.CloseNow() })
	return c
}

func send(t *testing.T, c *websocket.Conn, msg string) {
	t.Helper()
	if err := c.Write(context.Background(), websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

const iphoneHello = `{"type":"hello","pageUrl":"http://192.168.0.12:8787/","extra":{"userAgent":"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1","viewport":{"width":390,"height":844},"isSecureContext":false}}`

func TestMCPIntegration(t *testing.T) {
	h := newHarness(t, startOpts{})

	// O proxy injeta o agent.js na página de teste.
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", h.sess.ProxyPort))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "/__mobdev/agent.js?k="+h.sess.DeviceKey) {
		t.Fatal("agent.js não injetado")
	}

	var started struct {
		ID             string `json:"id"`
		Reused         bool   `json:"reused"`
		MessageForUser string `json:"messageForUser"`
	}
	h.call("start_session", map[string]any{"port": h.sess.TargetPort}, &started)
	if !started.Reused || started.ID != h.sess.ID || !strings.Contains(started.MessageForUser, "Abra no celular") {
		t.Fatalf("start_session: %+v", started)
	}

	dev := h.fakeDevice("d_iphone")
	send(t, dev, iphoneHello)

	var devs devicesOutT
	for i := 0; i < 50; i++ {
		h.call("list_devices", nil, &devs)
		if len(devs.Devices) == 1 && devs.Devices[0].Name == "iPhone Safari" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(devs.Devices) != 1 || !devs.Devices[0].Connected || devs.Devices[0].IsSecureContext {
		t.Fatalf("list_devices: %+v", devs)
	}

	var status struct {
		Active  bool `json:"active"`
		Runtime struct {
			LastSeq     int64 `json:"lastSeq"`
			Diagnostics []struct {
				Code string `json:"code"`
			} `json:"diagnostics"`
		} `json:"runtime"`
	}
	h.call("get_status", nil, &status)
	if !status.Active || len(status.Runtime.Diagnostics) != 1 || status.Runtime.Diagnostics[0].Code != "insecure_context" {
		t.Fatalf("get_status: %+v", status)
	}
	cursor := status.Runtime.LastSeq

	// O usuário "toca no botão de erro" enquanto o agente espera.
	go func() {
		time.Sleep(300 * time.Millisecond)
		send(t, dev, `{"type":"console","level":"log","message":"antes do erro","args":["antes do erro"]}`)
		send(t, dev, `{"type":"error","level":"error","message":"Cannot read properties of undefined (reading 'id')","stack":"TypeError: Cannot read properties of undefined (reading 'id')\n    at HTMLButtonElement.<anonymous> (http://192.168.0.12:8787/:40:20)"}`)
	}()
	var waited struct {
		Events []struct {
			Seq     int64  `json:"seq"`
			Level   string `json:"level"`
			Message string `json:"message"`
		} `json:"events"`
		NextCursor int64 `json:"nextCursor"`
		TimedOut   bool  `json:"timedOut"`
	}
	h.call("wait_for_events", map[string]any{"since": cursor, "timeoutSeconds": 10, "levels": []string{"error"}}, &waited)
	if waited.TimedOut || len(waited.Events) != 1 || !strings.Contains(waited.Events[0].Message, "reading 'id'") {
		t.Fatalf("wait_for_events: %+v", waited)
	}

	var last struct {
		Found bool `json:"found"`
		Event struct {
			Stack string `json:"stack"`
		} `json:"event"`
		Context []struct {
			Message string `json:"message"`
		} `json:"context"`
	}
	h.call("get_last_error", nil, &last)
	if !last.Found || !strings.Contains(last.Event.Stack, ":40:20") || last.Context[len(last.Context)-1].Message != "antes do erro" {
		t.Fatalf("get_last_error: %+v", last)
	}

	// get_logs sem filtros: no máximo 50 e informa os omitidos.
	for i := 0; i < 60; i++ {
		send(t, dev, fmt.Sprintf(`{"type":"console","level":"log","message":"%s"}`, strings.Repeat("x", 900)))
	}
	var logs struct {
		Events []struct {
			Message   string `json:"message"`
			Truncated bool   `json:"truncated"`
		} `json:"events"`
		NextCursor int64 `json:"nextCursor"`
		HasMore    bool  `json:"hasMore"`
		Omitted    int64 `json:"omitted"`
	}
	for i := 0; i < 50; i++ {
		h.call("get_logs", map[string]any{"since": waited.NextCursor}, &logs)
		if len(logs.Events) == 50 && logs.Omitted == 10 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(logs.Events) != 50 || !logs.HasMore || logs.Omitted != 10 || len(logs.Events[0].Message) > 510 || !logs.Events[0].Truncated {
		t.Fatalf("get_logs: %d eventos, hasMore %v, omitted %d", len(logs.Events), logs.HasMore, logs.Omitted)
	}

	var stopped struct {
		OK bool `json:"ok"`
	}
	h.call("stop_session", nil, &stopped)
	if !stopped.OK {
		t.Fatal("stop_session")
	}
	select {
	case <-h.done:
		h.done <- nil // o Cleanup também espera
	case <-time.After(10 * time.Second):
		t.Fatal("sessão não encerrou")
	}
	res := h.call("get_logs", nil, nil)
	if !res.IsError || !strings.Contains(errText(res), "start_session") {
		t.Fatalf("sem sessão deveria sugerir start_session: %q", errText(res))
	}
}

type devicesOutT struct {
	Devices []struct {
		Name            string `json:"name"`
		Connected       bool   `json:"connected"`
		IsSecureContext bool   `json:"isSecureContext"`
	} `json:"devices"`
}

// respondCommands faz o aparelho falso responder aos comandos com o JSON de value devolvido por fn.
func respondCommands(c *websocket.Conn, fn func(name string) string) {
	go func() {
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var m struct{ Type, ID, Name string }
			json.Unmarshal(data, &m)
			if m.Type == "command" {
				msg := fmt.Sprintf(`{"type":"command_result","id":%q,"ok":true,"value":%s}`, m.ID, fn(m.Name))
				c.Write(context.Background(), websocket.MessageText, []byte(msg))
			}
		}
	}()
}

func TestMCPCommandTools(t *testing.T) {
	h := newHarness(t, startOpts{})
	dev := h.fakeDevice("d_iphone")
	send(t, dev, iphoneHello)
	respondCommands(dev, func(name string) string {
		switch name {
		case "dom_snapshot":
			return `{"tree":{"tag":"body","children":[{"tag":"button","text":"erro","selector":"#throw"}]}}`
		case "get_computed":
			return `{"styles":{"display":"block"}}`
		}
		return `{"clicked":"<button#throw>"}`
	})
	for i := 0; i < 100; i++ {
		var devs devicesOutT
		if h.call("list_devices", nil, &devs); len(devs.Devices) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	var snap struct {
		Value struct {
			Tree struct {
				Children []struct{ Selector string } `json:"children"`
			} `json:"tree"`
		} `json:"value"`
	}
	if res := h.call("get_dom_snapshot", nil, &snap); res.IsError || snap.Value.Tree.Children[0].Selector != "#throw" {
		t.Fatalf("get_dom_snapshot: %q %+v", errText(res), snap)
	}
	var click struct {
		OK    bool           `json:"ok"`
		Value map[string]any `json:"value"`
	}
	if res := h.call("interact", map[string]any{"action": "click", "selector": "#throw"}, &click); res.IsError || !click.OK {
		t.Fatalf("interact: %q", errText(res))
	}
	if res := h.call("get_computed_styles", map[string]any{"selector": "#throw"}, nil); res.IsError {
		t.Fatalf("get_computed_styles: %q", errText(res))
	}
	if res := h.call("interact", map[string]any{"action": "swipe", "selector": "#x"}, nil); !res.IsError {
		t.Fatal("action inválida aceita")
	}
	// Sessão sem allowEval: eval_on_device explica como habilitar.
	if res := h.call("eval_on_device", map[string]any{"code": "1"}, nil); !res.IsError || !strings.Contains(errText(res), "allow-eval") {
		t.Fatalf("eval sem opt-in: %q", errText(res))
	}
}
