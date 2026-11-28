// Package control expõe a API local (só 127.0.0.1) usada pela CLI e pelo servidor MCP.
package control

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/store"
)

// MaxWait é o maior timeout aceito no long polling.
const MaxWait = 60 * time.Second

// Status é a resposta de GET /status.
type Status struct {
	StartedAt        time.Time        `json:"startedAt"`
	UptimeSeconds    int64            `json:"uptimeSeconds"`
	DevicesConnected int              `json:"devicesConnected"`
	DevicesTotal     int              `json:"devicesTotal"`
	TotalEvents      int              `json:"totalEvents"`
	LastSeq          int64            `json:"lastSeq"`
	Diagnostics      []hub.Diagnostic `json:"diagnostics"`
}

// EventsPage é a resposta de GET /events e /events/wait.
type EventsPage struct {
	Events     []store.Event `json:"events"`
	NextCursor int64         `json:"nextCursor"`
}

// Server atende a API de controle.
type Server struct {
	Token     string
	Store     *store.Store
	Hub       *hub.Hub
	StartedAt time.Time
	// Shutdown (opcional) encerra o daemon; chamado por POST /shutdown.
	Shutdown func()
	// AllowEval libera POST /devices/{id}/eval (opt-in com --allow-eval).
	AllowEval bool
}

// Listen abre um listener em 127.0.0.1 numa porta aleatória. Nunca em outra interface.
func Listen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// Handler devolve o roteador com autenticação por token.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", s.status)
	mux.HandleFunc("GET /devices", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Hub.Devices())
	})
	mux.HandleFunc("GET /diagnostics", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"diagnostics": s.Hub.Diagnostics()})
	})
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("GET /events/wait", s.wait)
	mux.HandleFunc("GET /events/last-error", s.lastError)
	s.commandRoutes(mux)
	mux.HandleFunc("POST /shutdown", func(w http.ResponseWriter, r *http.Request) {
		if s.Shutdown == nil {
			writeError(w, http.StatusNotImplemented, "shutdown indisponível")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		go s.Shutdown()
	})
	return s.auth(mux)
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || s.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
			writeError(w, http.StatusUnauthorized, "token inválido")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	devs := s.Hub.Devices()
	connected := 0
	for _, d := range devs {
		if d.Connected {
			connected++
		}
	}
	writeJSON(w, http.StatusOK, Status{
		StartedAt:        s.StartedAt,
		UptimeSeconds:    int64(time.Since(s.StartedAt).Seconds()),
		DevicesConnected: connected,
		DevicesTotal:     len(devs),
		TotalEvents:      s.Store.Count(),
		LastSeq:          s.Store.LastSeq(),
		Diagnostics:      s.Hub.Diagnostics(),
	})
}

// parseQuery lê since, before, limit, level, type, device e contains.
func parseQuery(r *http.Request) (store.Query, error) {
	v := r.URL.Query()
	var q store.Query
	var err error
	num := func(name string) int64 {
		if err != nil || v.Get(name) == "" {
			return 0
		}
		var n int64
		n, err = strconv.ParseInt(v.Get(name), 10, 64)
		return n
	}
	q.Since = num("since")
	q.Before = num("before")
	q.Limit = int(num("limit"))
	q.Levels = splitList(v.Get("level"))
	q.Types = splitList(v.Get("type"))
	q.DeviceID = v.Get("device")
	q.Contains = v.Get("contains")
	return q, err
}

func splitList(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "parâmetro inválido: "+err.Error())
		return
	}
	evs, next := s.Store.Read(q)
	writeJSON(w, http.StatusOK, EventsPage{Events: evs, NextCursor: next})
}

func (s *Server) wait(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "parâmetro inválido: "+err.Error())
		return
	}
	timeout := 30 * time.Second
	if t := r.URL.Query().Get("timeout"); t != "" {
		secs, err := strconv.ParseFloat(t, 64)
		if err != nil || secs < 0 {
			writeError(w, http.StatusBadRequest, "timeout inválido")
			return
		}
		timeout = time.Duration(secs * float64(time.Second))
	}
	timeout = min(timeout, MaxWait)
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	page := WaitEvents(ctx, s.Store, q)
	writeJSON(w, http.StatusOK, page)
}

// WaitEvents bloqueia até haver eventos que casem com q ou o contexto acabar.
func WaitEvents(ctx context.Context, st *store.Store, q store.Query) EventsPage {
	for {
		changed := st.Changed()
		evs, next := st.Read(q)
		if len(evs) > 0 {
			return EventsPage{Events: evs, NextCursor: next}
		}
		q.Since = next // pula o que foi filtrado
		select {
		case <-changed:
		case <-ctx.Done():
			return EventsPage{Events: []store.Event{}, NextCursor: next}
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// LastError é a resposta de GET /events/last-error.
type LastError struct {
	Event   *store.Event  `json:"event"`
	Context []store.Event `json:"context"`
}

// FindLastError devolve o último evento de nível error e os 10 eventos anteriores do mesmo aparelho.
func FindLastError(st *store.Store, deviceID string) LastError {
	errs := st.Tail(store.Query{Levels: []string{"error"}, DeviceID: deviceID}, 1)
	if len(errs) == 0 {
		return LastError{Context: []store.Event{}}
	}
	e := errs[0]
	return LastError{Event: &e, Context: st.Tail(store.Query{Before: e.Seq, DeviceID: e.DeviceID}, 10)}
}

func (s *Server) lastError(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, FindLastError(s.Store, r.URL.Query().Get("device")))
}
