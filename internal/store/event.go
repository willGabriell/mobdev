// Package store grava e lê os eventos da sessão.
package store

import (
	"encoding/json"
	"time"
)

// Event é uma linha do events.jsonl. Formato descrito em docs/ARCHITECTURE.md.
type Event struct {
	Seq      int64           `json:"seq"`
	Ts       time.Time       `json:"ts"`
	DeviceID string          `json:"deviceId,omitempty"`
	Type     string          `json:"type"`
	Level    string          `json:"level,omitempty"`
	Message  string          `json:"message,omitempty"`
	Args     json.RawMessage `json:"args,omitempty"`
	Stack    string          `json:"stack,omitempty"`
	PageURL  string          `json:"pageUrl,omitempty"`
	Extra    map[string]any  `json:"extra,omitempty"`
}
