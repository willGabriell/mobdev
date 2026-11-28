package hub

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/willGabriell/mobdev/internal/store"
)

// Diagnostic é um problema de ambiente detectado num aparelho.
type Diagnostic struct {
	Code     string    `json:"code"`
	DeviceID string    `json:"deviceId"`
	Message  string    `json:"message"`
	Hint     string    `json:"hint"`
	Seq      int64     `json:"seq"`
	Ts       time.Time `json:"ts"`
}

var hmrRe = regexp.MustCompile(`(?i)\[vite\] (failed to connect|server connection lost)|\[webpack-dev-server\] (disconnected|trying to reconnect)|websocket.*:(5173|4200|24678|3000|8080)\b`)

// diagnose olha um evento recém publicado e gera diagnósticos (um por aparelho e código).
func (h *Hub) diagnose(e store.Event) {
	var d *Diagnostic
	switch {
	case e.Type == "hello" && e.Extra["isSecureContext"] == false:
		d = &Diagnostic{
			Code:    "insecure_context",
			Message: "A página não está em contexto seguro (isSecureContext = false).",
			Hint: "Câmera, geolocalização, service worker, clipboard e outras APIs não vão funcionar. " +
				"Acesse por HTTPS: `mobdev start <porta> --tunnel`.",
		}
	case e.Type == "network" && strings.HasPrefix(e.PageURL, "https://"):
		u, _ := e.Extra["url"].(string)
		if strings.HasPrefix(u, "http://") {
			d = &Diagnostic{
				Code:    "mixed_content",
				Message: "Página em HTTPS fazendo request para http://: " + u,
				Hint:    "O navegador bloqueia mixed content. Use URL relativa ou https:// para esse recurso.",
			}
		}
	case (e.Type == "console" || e.Type == "error") && hmrRe.MatchString(e.Message):
		d = &Diagnostic{
			Code:    "hmr_failed",
			Message: "O cliente de HMR não conseguiu conectar: " + e.Message,
			Hint: "Pelo túnel o HMR precisa usar a porta 443. Vite: `server: { hmr: { clientPort: 443 } }` " +
				"(e `protocol: 'wss'` se necessário). Angular (webpack): `ng serve --public-host <host-publico>:443` " +
				"ou desligue com `--live-reload=false`.",
		}
	}
	if d == nil {
		return
	}
	d.DeviceID = e.DeviceID
	key := d.DeviceID + "|" + d.Code
	h.mu.Lock()
	if _, seen := h.diags[key]; seen {
		h.mu.Unlock()
		return
	}
	h.diags[key] = d
	h.mu.Unlock()

	pub := h.Publish(store.Event{
		DeviceID: d.DeviceID, Type: "diagnostic", Level: "warn", Message: d.Message,
		Extra: map[string]any{"code": d.Code, "hint": d.Hint},
	})
	h.mu.Lock()
	d.Seq, d.Ts = pub.Seq, pub.Ts
	h.mu.Unlock()
}

// Diagnostics lista os diagnósticos da sessão em ordem de detecção.
func (h *Hub) Diagnostics() []Diagnostic {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Diagnostic, 0, len(h.diags))
	for _, d := range h.diags {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}
