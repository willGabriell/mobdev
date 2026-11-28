package control

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/store"
)

type env struct {
	st  *store.Store
	hub *hub.Hub
	cli *Client
	srv *httptest.Server
}

func setup(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h := hub.New("KEY", func(e store.Event) { st.Append(e) })
	s := &Server{Token: "TOKEN", Store: st, Hub: h, StartedAt: time.Now()}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &env{st: st, hub: h, srv: srv, cli: &Client{BaseURL: srv.URL, Token: "TOKEN", HTTP: srv.Client()}}
}

func TestUnauthorized(t *testing.T) {
	e := setup(t)
	for _, path := range []string{"/status", "/devices", "/events", "/events/wait"} {
		resp, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s sem token: %d", path, resp.StatusCode)
		}
	}
	bad := &Client{BaseURL: e.srv.URL, Token: "errado", HTTP: e.srv.Client()}
	var apiErr *APIError
	if _, err := bad.Status(context.Background()); !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("token errado: %v", err)
	}
}

func TestEventsFiltersMatchStore(t *testing.T) {
	e := setup(t)
	for i, lv := range []string{"log", "error", "warn", "error"} {
		e.hub.Publish(store.Event{DeviceID: "d_a", Type: "console", Level: lv, Message: strings.Repeat("x", i) + "alvo"})
	}
	q := store.Query{Levels: []string{"error"}, Contains: "ALVO", Limit: 1}
	want, wantCur := e.st.Read(q)
	got, err := e.cli.Events(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != len(want) || got.Events[0].Seq != want[0].Seq || got.NextCursor != wantCur {
		t.Fatalf("api %+v != store %+v %d", got, want, wantCur)
	}
	st, err := e.cli.Status(context.Background())
	if err != nil || st.TotalEvents != 4 || st.LastSeq != 4 {
		t.Fatalf("status %+v %v", st, err)
	}
}

func TestLongPollReturnsEarly(t *testing.T) {
	e := setup(t)
	e.hub.Publish(store.Event{Type: "console", Level: "log", Message: "velho"})
	go func() {
		time.Sleep(200 * time.Millisecond)
		e.hub.Publish(store.Event{Type: "console", Level: "log", Message: "ignorado pelo filtro"})
		time.Sleep(100 * time.Millisecond)
		e.hub.Publish(store.Event{Type: "console", Level: "error", Message: "novo"})
	}()
	start := time.Now()
	page, err := e.cli.Wait(context.Background(), store.Query{Since: 1, Levels: []string{"error"}}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("long polling esperou o timeout")
	}
	if len(page.Events) != 1 || page.Events[0].Message != "novo" || page.NextCursor != 3 {
		t.Fatalf("page %+v", page)
	}
	// Timeout sem eventos devolve vazio e o cursor atual.
	page, err = e.cli.Wait(context.Background(), store.Query{Since: 3}, 300*time.Millisecond)
	if err != nil || len(page.Events) != 0 || page.NextCursor != 3 {
		t.Fatalf("timeout: %+v %v", page, err)
	}
}

func TestLastError(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	le, err := e.cli.LastError(ctx, "")
	if err != nil || le.Event != nil {
		t.Fatalf("vazio: %+v %v", le, err)
	}
	for i := 0; i < 15; i++ {
		e.hub.Publish(store.Event{DeviceID: "d_a", Type: "console", Level: "log", Message: "ctx"})
	}
	e.hub.Publish(store.Event{DeviceID: "d_b", Type: "console", Level: "log", Message: "outro aparelho"})
	e.hub.Publish(store.Event{DeviceID: "d_a", Type: "error", Level: "error", Message: "boom", Stack: "at x"})
	e.hub.Publish(store.Event{DeviceID: "d_a", Type: "console", Level: "log", Message: "depois"})
	le, err = e.cli.LastError(ctx, "")
	if err != nil || le.Event == nil || le.Event.Message != "boom" || len(le.Context) != 10 {
		t.Fatalf("got %+v %v", le, err)
	}
	for _, c := range le.Context {
		if c.DeviceID != "d_a" || c.Seq >= le.Event.Seq {
			t.Fatalf("contexto inválido: %+v", c)
		}
	}
}
