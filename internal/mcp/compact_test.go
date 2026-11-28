package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/willGabriell/mobdev/internal/store"
)

func TestCompactLimits(t *testing.T) {
	big, _ := json.Marshal([]string{strings.Repeat("a", 5000)})
	e := store.Event{Message: strings.Repeat("é", 400), Args: big, Stack: strings.Repeat("s", 5000)}
	o := compact(e, maxStackLogs)
	if !o.Truncated || len(o.Message) > maxMessage+len("…") || len(o.Args.(string)) > maxArgsBytes+len("…") || len(o.Stack) > maxStackLogs+len("…") {
		t.Fatalf("limites não aplicados: msg %d args %d stack %d", len(o.Message), len(o.Args.(string)), len(o.Stack))
	}
	if !strings.HasSuffix(o.Message, "é…") {
		t.Fatal("cortou no meio de um caractere")
	}
	if full := compact(e, 0); len(full.Stack) != 5000 {
		t.Fatal("stack completa deveria ser mantida")
	}
	small := compact(store.Event{Message: "oi", Args: json.RawMessage(`["oi"]`)}, maxStackLogs)
	if small.Truncated || string(small.Args.(json.RawMessage)) != `["oi"]` {
		t.Fatalf("%+v", small)
	}
}
