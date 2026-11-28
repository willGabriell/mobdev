// Package hub mantém os aparelhos conectados via WebSocket e distribui os eventos.
package hub

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/willGabriell/mobdev/internal/store"
	"github.com/willGabriell/mobdev/web/agent"
)

// Viewport do aparelho no momento do hello.
type Viewport struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Device é o estado público de um aparelho.
type Device struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	UserAgent        string         `json:"userAgent"`
	Viewport         Viewport       `json:"viewport"`
	DevicePixelRatio float64        `json:"devicePixelRatio"`
	IsSecureContext  bool           `json:"isSecureContext"`
	Language         string         `json:"language,omitempty"`
	PageURL          string         `json:"pageUrl,omitempty"`
	Connected        bool           `json:"connected"`
	ConnectedAt      time.Time      `json:"connectedAt"`
	LastSeen         time.Time      `json:"lastSeen"`
	Hello            map[string]any `json:"hello,omitempty"`
}

type device struct {
	info  Device
	conns map[*websocket.Conn]struct{}
	last  *websocket.Conn // conexão mais recente, usada para comandos
}

// Hub recebe eventos dos aparelhos, atribui seq e repassa ao sink e aos inscritos.
type Hub struct {
	key  string
	sink func(store.Event)

	mu      sync.Mutex
	seq     int64
	devices map[string]*device
	subs    map[chan store.Event]struct{}
	diags   map[string]*Diagnostic
	pending map[string]*pending
}

// New cria um hub. sink (opcional) recebe cada evento em ordem, de forma síncrona.
func New(deviceKey string, sink func(store.Event)) *Hub {
	return &Hub{
		key:     deviceKey,
		sink:    sink,
		devices: map[string]*device{},
		subs:    map[chan store.Event]struct{}{},
		diags:   map[string]*Diagnostic{},
		pending: map[string]*pending{},
	}
}

// SetSeq define o último seq usado (ao reabrir um store existente).
func (h *Hub) SetSeq(n int64) {
	h.mu.Lock()
	h.seq = n
	h.mu.Unlock()
}

// Tipos que um aparelho pode enviar. Qualquer outro é descartado.
var deviceTypes = map[string]bool{
	"hello": true, "console": true, "error": true, "unhandledrejection": true,
	"network": true, "navigation": true, "visibility": true, "command_result": true,
}

var deviceIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ServeHTTP atende /__mobdev/agent.js, /__mobdev/ws e /__mobdev/beacon.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/__mobdev/agent.js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(agent.JS)
	case "/__mobdev/ws":
		if !h.authorized(r) {
			http.Error(w, "chave inválida", http.StatusUnauthorized)
			return
		}
		h.serveWS(w, r)
	case "/__mobdev/beacon":
		if r.Method != http.MethodPost || !h.authorized(r) {
			http.Error(w, "chave inválida", http.StatusUnauthorized)
			return
		}
		h.serveBeacon(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *Hub) authorized(r *http.Request) bool {
	k := r.URL.Query().Get("k")
	return h.key != "" && subtle.ConstantTimeCompare([]byte(k), []byte(h.key)) == 1 &&
		deviceIDRe.MatchString(r.URL.Query().Get("d"))
}

// incoming é o formato que o agent.js envia.
type incoming struct {
	Type    string          `json:"type"`
	Level   string          `json:"level"`
	Message string          `json:"message"`
	Args    json.RawMessage `json:"args"`
	Stack   string          `json:"stack"`
	PageURL string          `json:"pageUrl"`
	Ts      string          `json:"ts"`
	Extra   map[string]any  `json:"extra"`

	// Campos de command_result.
	ID    string          `json:"id"`
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value"`
	Error string          `json:"error"`
}

func (h *Hub) serveWS(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("d")
	// A chave autentica; a checagem de Origin quebraria acessos por túnel com Host reescrito.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20)
	h.attach(id, c)
	defer func() {
		h.detach(id, c)
		_ = c.CloseNow()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go h.keepAlive(ctx, id, c)

	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		h.handleMessage(id, data)
	}
}

func (h *Hub) keepAlive(ctx context.Context, id string, c *websocket.Conn) {
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			cancel()
			if err != nil {
				_ = c.CloseNow()
				return
			}
			h.touch(id)
		}
	}
}

func (h *Hub) serveBeacon(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("d")
	var msgs []json.RawMessage
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&msgs); err != nil {
		http.Error(w, "json inválido", http.StatusBadRequest)
		return
	}
	for _, m := range msgs {
		h.handleMessage(id, m)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Hub) handleMessage(id string, data []byte) {
	var in incoming
	if err := json.Unmarshal(data, &in); err != nil || !deviceTypes[in.Type] {
		return
	}
	extra := in.Extra
	if extra == nil {
		extra = map[string]any{}
	}
	if in.Ts != "" {
		extra["clientTs"] = in.Ts
	}
	if in.Type == "command_result" {
		h.commandResult(id, in, extra)
		return
	}
	h.diagnose(h.Publish(store.Event{
		DeviceID: id,
		Type:     in.Type,
		Level:    in.Level,
		Message:  in.Message,
		Args:     in.Args,
		Stack:    in.Stack,
		PageURL:  in.PageURL,
		Extra:    extra,
	}))
}

// Publish atribui seq e ts ao evento, atualiza o aparelho e distribui. Devolve o evento final.
func (h *Hub) Publish(e store.Event) store.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	e.Seq = h.seq
	e.Ts = time.Now().UTC()
	if d := h.devices[e.DeviceID]; d != nil {
		d.info.LastSeen = e.Ts
		if e.PageURL != "" {
			d.info.PageURL = e.PageURL
		}
		if e.Type == "hello" {
			applyHello(&d.info, e.Extra)
		}
	}
	if h.sink != nil {
		h.sink(e)
	}
	for ch := range h.subs {
		select {
		case ch <- e:
		default: // inscrito lento perde eventos, nunca trava o hub
		}
	}
	return e
}

func applyHello(d *Device, extra map[string]any) {
	d.Hello = extra
	if ua, ok := extra["userAgent"].(string); ok {
		d.UserAgent = ua
		d.Name = ShortName(ua)
	}
	if vp, ok := extra["viewport"].(map[string]any); ok {
		d.Viewport.Width, _ = vp["width"].(float64)
		d.Viewport.Height, _ = vp["height"].(float64)
	}
	d.DevicePixelRatio, _ = extra["devicePixelRatio"].(float64)
	d.IsSecureContext, _ = extra["isSecureContext"].(bool)
	d.Language, _ = extra["language"].(string)
}

func (h *Hub) attach(id string, c *websocket.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.devices[id]
	if d == nil {
		d = &device{info: Device{ID: id, Name: "Desconhecido"}, conns: map[*websocket.Conn]struct{}{}}
		h.devices[id] = d
	}
	now := time.Now().UTC()
	if len(d.conns) == 0 {
		d.info.ConnectedAt = now
	}
	d.conns[c] = struct{}{}
	d.last = c
	d.info.Connected = true
	d.info.LastSeen = now
}

func (h *Hub) detach(id string, c *websocket.Conn) {
	h.mu.Lock()
	d := h.devices[id]
	if d != nil {
		delete(d.conns, c)
		if d.last == c {
			d.last = nil
			for other := range d.conns {
				d.last = other
			}
		}
		d.info.Connected = len(d.conns) > 0
	}
	h.failPending(c, ErrDeviceGone)
	h.mu.Unlock()
	h.Publish(store.Event{DeviceID: id, Type: "disconnect", Message: "aparelho desconectado"})
}

func (h *Hub) touch(id string) {
	h.mu.Lock()
	if d := h.devices[id]; d != nil {
		d.info.LastSeen = time.Now().UTC()
	}
	h.mu.Unlock()
}

// Subscribe devolve um canal com os próximos eventos e uma função para cancelar.
func (h *Hub) Subscribe() (<-chan store.Event, func()) {
	ch := make(chan store.Event, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, ch)
			h.mu.Unlock()
		})
	}
}

// Devices lista os aparelhos vistos na sessão, conectados primeiro.
func (h *Hub) Devices() []Device {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Device, 0, len(h.devices))
	for _, d := range h.devices {
		out = append(out, d.info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Connected != out[j].Connected {
			return out[i].Connected
		}
		return out[i].ConnectedAt.Before(out[j].ConnectedAt)
	})
	return out
}

// DeviceName devolve o nome curto do aparelho, ou o próprio id se não houver hello.
func (h *Hub) DeviceName(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d := h.devices[id]; d != nil && d.info.UserAgent != "" {
		return d.info.Name
	}
	return id
}
