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
