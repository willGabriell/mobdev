package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/willGabriell/mobdev/internal/hub"
)

// reloadWait é quanto esperamos o hello depois de reload/navigate.
const reloadWait = 15 * time.Second

// CommandResponse é a resposta dos endpoints POST /devices/{id}/<comando>.
type CommandResponse struct {
	DeviceID string          `json:"deviceId"`
	OK       bool            `json:"ok"`
	Value    json.RawMessage `json:"value,omitempty"`
	Error    string          `json:"error,omitempty"`
	// PageURL é a URL do hello recebido depois de reload/navigate.
	PageURL string `json:"pageUrl,omitempty"`
}

// ReloadRequest é o corpo de POST /devices/{id}/reload.
type ReloadRequest struct {
	Hard bool `json:"hard,omitempty"`
}

// EvalRequest é o corpo de POST /devices/{id}/eval.
type EvalRequest struct {
	Code           string  `json:"code"`
	TimeoutSeconds float64 `json:"timeoutSeconds,omitempty"`
}

// Limites do eval.
const (
	MaxEvalCode   = 16 << 10
	MaxEvalResult = 64 << 10
)

// ErrEvalDisabled explica como habilitar o eval.
const ErrEvalDisabled = "eval desligado nesta sessão: inicie com `mobdev start <porta> --allow-eval` (ou allowEval: true no start_session)"

// NavigateRequest é o corpo de POST /devices/{id}/navigate.
type NavigateRequest struct {
	Path string `json:"path"`
}

func (s *Server) commandRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /devices/{id}/reload", func(w http.ResponseWriter, r *http.Request) {
		var req ReloadRequest
		if !decode(w, r, &req) {
			return
		}
		s.reloadLike(w, r, "reload", req)
	})
	mux.HandleFunc("POST /devices/{id}/eval", s.eval)
	for _, name := range []string{"dom_snapshot", "get_computed", "interact"} {
		mux.HandleFunc("POST /devices/{id}/"+name, s.passthrough(name))
	}
	mux.HandleFunc("POST /devices/{id}/navigate", func(w http.ResponseWriter, r *http.Request) {
		var req NavigateRequest
		if !decode(w, r, &req) {
			return
		}
		if !validPath(req.Path) {
			writeError(w, http.StatusBadRequest, "path precisa ser relativo à origem da página, ex.: /rota")
			return
		}
		s.reloadLike(w, r, "navigate", req)
	})
}

func validPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.HasPrefix(p, `/\`)
}

// deviceParam: "_" (ou vazio) significa "o único aparelho conectado".
func deviceParam(r *http.Request) string {
	id := r.PathValue("id")
	if id == "_" {
		return ""
	}
	return id
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "json inválido: "+err.Error())
		return false
	}
	return true
}

func commandError(w http.ResponseWriter, err error) {
	code := http.StatusConflict
	switch {
	case errors.Is(err, hub.ErrNoDevice):
		code = http.StatusNotFound
	case errors.Is(err, hub.ErrTimeout):
		code = http.StatusGatewayTimeout
	case errors.Is(err, hub.ErrDeviceGone):
		code = http.StatusBadGateway
	}
	writeError(w, code, err.Error())
}

// reloadLike envia o comando e só responde sucesso quando o aparelho manda um hello novo.
func (s *Server) reloadLike(w http.ResponseWriter, r *http.Request, name string, payload any) {
	dev, err := s.Hub.ResolveDevice(deviceParam(r))
	if err != nil {
		commandError(w, err)
		return
	}
	events, unsub := s.Hub.Subscribe()
	defer unsub()
	res, err := s.Hub.SendCommand(r.Context(), dev, name, payload, 0)
	if err != nil {
		commandError(w, err)
		return
	}
	out := CommandResponse{DeviceID: dev, OK: res.OK, Value: res.Value, Error: res.Error}
	if !res.OK {
		writeJSON(w, http.StatusUnprocessableEntity, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), reloadWait)
	defer cancel()
	for {
		select {
		case e := <-events:
			if e.Type == "hello" && e.DeviceID == dev && e.Seq > res.Seq {
				out.PageURL = e.PageURL
				writeJSON(w, http.StatusOK, out)
				return
			}
		case <-ctx.Done():
			writeError(w, http.StatusGatewayTimeout, "comando enviado, mas o aparelho não reconectou depois de recarregar")
			return
		}
	}
}

func (s *Server) eval(w http.ResponseWriter, r *http.Request) {
	if !s.AllowEval {
		writeError(w, http.StatusForbidden, ErrEvalDisabled)
		return
	}
	var req EvalRequest
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Code) == "" {
		writeError(w, http.StatusBadRequest, "code vazio")
		return
	}
	if len(req.Code) > MaxEvalCode {
		writeError(w, http.StatusRequestEntityTooLarge, "code maior que 16 KB")
		return
	}
	dev, err := s.Hub.ResolveDevice(deviceParam(r))
	if err != nil {
		commandError(w, err)
		return
	}
	timeout := time.Duration(req.TimeoutSeconds * float64(time.Second))
	res, err := s.Hub.SendCommand(r.Context(), dev, "eval", map[string]string{"code": req.Code}, min(timeout, MaxWait))
	if err != nil {
		commandError(w, err)
		return
	}
	out := CommandResponse{DeviceID: dev, OK: res.OK, Value: res.Value, Error: res.Error}
	if len(out.Value) > MaxEvalResult {
		out = CommandResponse{DeviceID: dev, Error: "resultado maior que 64 KB"}
	}
	if !out.OK {
		writeJSON(w, http.StatusUnprocessableEntity, out)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DOMSnapshotRequest é o corpo de POST /devices/{id}/dom_snapshot.
type DOMSnapshotRequest struct {
	Selector string `json:"selector,omitempty"`
	MaxDepth int    `json:"maxDepth,omitempty"`
}

// ComputedRequest é o corpo de POST /devices/{id}/get_computed.
type ComputedRequest struct {
	Selector   string   `json:"selector"`
	Properties []string `json:"properties,omitempty"`
}

// InteractRequest é o corpo de POST /devices/{id}/interact.
type InteractRequest struct {
	Action   string `json:"action"`
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text,omitempty"`
}

// passthrough repassa o corpo como payload de um comando que não executa código arbitrário.
func (s *Server) passthrough(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if !decode(w, r, &payload) {
			return
		}
		dev, err := s.Hub.ResolveDevice(deviceParam(r))
		if err != nil {
			commandError(w, err)
			return
		}
		res, err := s.Hub.SendCommand(r.Context(), dev, name, payload, 0)
		if err != nil {
			commandError(w, err)
			return
		}
		out := CommandResponse{DeviceID: dev, OK: res.OK, Value: res.Value, Error: res.Error}
		if !out.OK {
			writeJSON(w, http.StatusUnprocessableEntity, out)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}
