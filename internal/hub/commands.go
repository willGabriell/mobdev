package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/willGabriell/mobdev/internal/store"
)

// DefaultCommandTimeout é o tempo padrão de espera pelo resultado de um comando.
const DefaultCommandTimeout = 10 * time.Second

var (
	// ErrNoDevice: nenhum aparelho conectado ou o id não existe.
	ErrNoDevice = errors.New("aparelho não conectado")
	// ErrDeviceGone: o aparelho desconectou antes de responder.
	ErrDeviceGone = errors.New("o aparelho desconectou durante o comando")
	// ErrTimeout: o aparelho não respondeu a tempo.
	ErrTimeout = errors.New("o aparelho não respondeu a tempo")
)

// CommandResult é a resposta do agent.js a um comando.
type CommandResult struct {
	ID    string          `json:"id"`
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
	// Seq do evento command_result no JSONL.
	Seq int64 `json:"seq"`
}

type reply struct {
	res CommandResult
	err error
}

type pending struct {
	device string
	name   string
	conn   *websocket.Conn
	ch     chan reply
}

// ResolveDevice devolve o id do aparelho. Vazio só vale se houver exatamente um aparelho conectado.
func (h *Hub) ResolveDevice(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id != "" {
		if d := h.devices[id]; d != nil && d.last != nil {
			return id, nil
		}
		return "", fmt.Errorf("%w: %s", ErrNoDevice, id)
	}
	var connected []string
	for did, d := range h.devices {
		if d.last != nil {
			connected = append(connected, did)
		}
	}
	switch len(connected) {
	case 0:
		return "", fmt.Errorf("%w: nenhum aparelho conectado", ErrNoDevice)
	case 1:
		return connected[0], nil
	}
	return "", fmt.Errorf("há %d aparelhos conectados (%s): informe o deviceId", len(connected), strings.Join(connected, ", "))
}

// SendCommand envia um comando ao aparelho e espera o resultado. deviceID vazio = único aparelho conectado.
// Comando e resultado ficam gravados no JSONL (auditoria).
func (h *Hub) SendCommand(ctx context.Context, deviceID, name string, payload any, timeout time.Duration) (CommandResult, error) {
	dev, err := h.ResolveDevice(deviceID)
	if err != nil {
		return CommandResult{}, err
	}
	if timeout <= 0 {
		timeout = DefaultCommandTimeout
	}
	id := "c_" + randomID()
	msg, err := json.Marshal(map[string]any{"type": "command", "id": id, "name": name, "payload": payload})
	if err != nil {
		return CommandResult{}, err
	}

	h.mu.Lock()
	d := h.devices[dev]
	if d == nil || d.last == nil {
		h.mu.Unlock()
		return CommandResult{}, fmt.Errorf("%w: %s", ErrNoDevice, dev)
	}
	p := &pending{device: dev, name: name, conn: d.last, ch: make(chan reply, 1)}
	h.pending[id] = p
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pending, id)
		h.mu.Unlock()
	}()

	h.Publish(store.Event{DeviceID: dev, Type: "command", Level: "info", Message: name,
		Extra: map[string]any{"id": id, "name": name, "payload": payload}})

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := p.conn.Write(ctx, websocket.MessageText, msg); err != nil {
		return CommandResult{}, fmt.Errorf("%w: %v", ErrDeviceGone, err)
	}
	select {
	case r := <-p.ch:
		return r.res, r.err
	case <-ctx.Done():
		h.Publish(store.Event{DeviceID: dev, Type: "command_result", Level: "error", Message: name + ": sem resposta",
			Extra: map[string]any{"id": id, "ok": false, "error": ErrTimeout.Error()}})
		return CommandResult{ID: id, Error: ErrTimeout.Error()}, ErrTimeout
	}
}

// commandResult grava o resultado e entrega a quem está esperando, se o id foi enviado a este aparelho.
func (h *Hub) commandResult(dev string, in incoming, extra map[string]any) {
	h.mu.Lock()
	p := h.pending[in.ID]
	h.mu.Unlock()
	if p == nil || p.device != dev {
		return // resultado sem comando correspondente: descartado
	}
	extra["id"] = in.ID
	extra["ok"] = in.OK
	if in.Error != "" {
		extra["error"] = in.Error
	}
	if len(in.Value) > 0 {
		extra["value"] = in.Value
	}
	level, msg := "info", p.name+": ok"
	if !in.OK {
		level, msg = "error", p.name+": "+in.Error
	}
	e := h.Publish(store.Event{DeviceID: dev, Type: "command_result", Level: level, Message: msg,
		PageURL: in.PageURL, Extra: extra})
	select {
	case p.ch <- reply{res: CommandResult{ID: in.ID, OK: in.OK, Value: in.Value, Error: in.Error, Seq: e.Seq}}:
	default:
	}
}

// failPending encerra os comandos que esperavam resposta pela conexão c. Chamar com h.mu travado.
func (h *Hub) failPending(c *websocket.Conn, err error) {
	for _, p := range h.pending {
		if p.conn == c {
			select {
			case p.ch <- reply{err: err}:
			default:
			}
		}
	}
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
