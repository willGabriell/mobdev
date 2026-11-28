package mcp

import (
	"context"
	"encoding/json"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/willGabriell/mobdev/internal/control"
	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/store"
)

// Limites da saída das tools (o JSONL guarda tudo completo).
const (
	maxMessage   = 500
	maxArgsBytes = 2048
	maxStackLogs = 2000
	defaultLimit = 50
	maxLimit     = 200
)

type eventOut struct {
	Seq       int64          `json:"seq"`
	Ts        time.Time      `json:"ts"`
	DeviceID  string         `json:"deviceId,omitempty"`
	Type      string         `json:"type"`
	Level     string         `json:"level,omitempty"`
	Message   string         `json:"message,omitempty"`
	Args      any            `json:"args,omitempty"`
	Stack     string         `json:"stack,omitempty"`
	PageURL   string         `json:"pageUrl,omitempty"`
	Extra     map[string]any `json:"extra,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
}

func cut(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…", true
}

// compact aplica os limites de tamanho. stackLimit <= 0 mantém a stack inteira.
func compact(e store.Event, stackLimit int) eventOut {
	o := eventOut{
		Seq: e.Seq, Ts: e.Ts, DeviceID: e.DeviceID, Type: e.Type, Level: e.Level,
		Stack: e.Stack, PageURL: e.PageURL, Extra: e.Extra,
	}
	var t bool
	o.Message, t = cut(e.Message, maxMessage)
	o.Truncated = o.Truncated || t
	if len(e.Args) > 0 {
		if len(e.Args) > maxArgsBytes {
			o.Args, _ = cut(string(e.Args), maxArgsBytes)
			o.Truncated = true
		} else {
			o.Args = json.RawMessage(e.Args)
		}
	}
	if stackLimit > 0 {
		o.Stack, t = cut(e.Stack, stackLimit)
		o.Truncated = o.Truncated || t
	}
	return o
}

func compactAll(evs []store.Event, stackLimit int) []eventOut {
	out := make([]eventOut, len(evs))
	for i, e := range evs {
		out[i] = compact(e, stackLimit)
	}
	return out
}

type deviceOut struct {
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	UserAgent       string       `json:"userAgent"`
	Viewport        hub.Viewport `json:"viewport"`
	IsSecureContext bool         `json:"isSecureContext"`
	Connected       bool         `json:"connected"`
	LastSeen        time.Time    `json:"lastSeen"`
	PageURL         string       `json:"pageUrl,omitempty"`
}

type devicesOut struct {
	Devices []deviceOut `json:"devices"`
}

type logsIn struct {
	Since    int64    `json:"since,omitempty" jsonschema:"cursor: só eventos com seq maior que este (use o nextCursor anterior)"`
	Limit    int      `json:"limit,omitempty" jsonschema:"máximo de eventos (padrão 50, máximo 200)"`
	Levels   []string `json:"levels,omitempty" jsonschema:"níveis: debug, log, info, warn, error"`
	Types    []string `json:"types,omitempty" jsonschema:"tipos: hello, console, error, unhandledrejection, network, navigation, visibility, diagnostic, disconnect, command, command_result"`
	DeviceID string   `json:"deviceId,omitempty" jsonschema:"id do aparelho"`
	Contains string   `json:"contains,omitempty" jsonschema:"texto contido na mensagem"`
}

type logsOut struct {
	Events     []eventOut `json:"events"`
	NextCursor int64      `json:"nextCursor"`
	HasMore    bool       `json:"hasMore"`
	Omitted    int64      `json:"omitted,omitempty"`
	Note       string     `json:"note,omitempty"`
}

type lastErrorIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"id do aparelho (padrão: qualquer um)"`
}

type lastErrorOut struct {
	Found   bool       `json:"found"`
	Event   *eventOut  `json:"event,omitempty"`
	Context []eventOut `json:"context"`
}

type waitIn struct {
	Since          int64    `json:"since" jsonschema:"cursor: espera eventos com seq maior que este (lastSeq do get_status ou nextCursor anterior)"`
	TimeoutSeconds float64  `json:"timeoutSeconds,omitempty" jsonschema:"tempo máximo de espera (padrão 30, máximo 60)"`
	Levels         []string `json:"levels,omitempty" jsonschema:"só estes níveis (ex.: [\"error\"])"`
}

type waitOut struct {
	Events     []eventOut `json:"events"`
	NextCursor int64      `json:"nextCursor"`
	TimedOut   bool       `json:"timedOut"`
}

func (s *Server) readTools(srv *sdk.Server) {
	ro := &sdk.ToolAnnotations{ReadOnlyHint: true}

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "list_devices",
		Description: "Aparelhos da sessão: nome curto, user agent, viewport, isSecureContext e se está conectado.",
		Annotations: ro,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, *devicesOut, error) {
		_, c, err := current()
		if err != nil {
			return nil, nil, err
		}
		devs, err := c.Devices(ctx)
		if err != nil {
			return nil, nil, err
		}
		out := &devicesOut{Devices: make([]deviceOut, 0, len(devs))}
		for _, d := range devs {
			out.Devices = append(out.Devices, deviceOut{
				ID: d.ID, Name: d.Name, UserAgent: d.UserAgent, Viewport: d.Viewport,
				IsSecureContext: d.IsSecureContext, Connected: d.Connected, LastSeen: d.LastSeen, PageURL: d.PageURL,
			})
		}
		return nil, out, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "get_logs",
		Description: "Lê eventos do aparelho (console, erros, rede...) a partir de um cursor. Guarde nextCursor e passe como since " +
			"na próxima chamada para ver só o que é novo. Mensagens são truncadas em 500 caracteres e args em 2 KB.",
		Annotations: ro,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in logsIn) (*sdk.CallToolResult, *logsOut, error) {
		_, c, err := current()
		if err != nil {
			return nil, nil, err
		}
		limit := in.Limit
		if limit <= 0 {
			limit = defaultLimit
		}
		limit = min(limit, maxLimit)
		q := store.Query{Since: in.Since, Limit: limit, Levels: in.Levels, Types: in.Types, DeviceID: in.DeviceID, Contains: in.Contains}
		// Status antes de Events: lastSeq nunca passa do que a leitura viu.
		st, err := c.Status(ctx)
		if err != nil {
			return nil, nil, err
		}
		page, err := c.Events(ctx, q)
		if err != nil {
			return nil, nil, err
		}
		out := &logsOut{Events: compactAll(page.Events, maxStackLogs), NextCursor: page.NextCursor, HasMore: len(page.Events) == limit || page.NextCursor < st.LastSeq}
		unfiltered := len(in.Levels) == 0 && len(in.Types) == 0 && in.DeviceID == "" && in.Contains == ""
		if out.HasMore && unfiltered {
			out.Omitted = max(st.LastSeq-page.NextCursor, 0)
			out.Note = "há mais eventos: chame de novo com since = nextCursor ou use filtros (levels, types, contains)"
		} else if out.HasMore {
			out.Note = "pode haver mais eventos: chame de novo com since = nextCursor"
		}
		return nil, out, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "get_last_error",
		Description: "Último erro (nível error) com a stack completa e os 10 eventos anteriores do mesmo aparelho como contexto.",
		Annotations: ro,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in lastErrorIn) (*sdk.CallToolResult, *lastErrorOut, error) {
		_, c, err := current()
		if err != nil {
			return nil, nil, err
		}
		le, err := c.LastError(ctx, in.DeviceID)
		if err != nil {
			return nil, nil, err
		}
		out := &lastErrorOut{Context: compactAll(le.Context, maxStackLogs)}
		if le.Event != nil {
			e := compact(*le.Event, 0)
			out.Found, out.Event = true, &e
		}
		return nil, out, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "wait_for_events",
		Description: "Espera (long polling) por eventos novos depois de since e retorna assim que chegarem, ou vazio no timeout. " +
			"Use depois de pedir ao usuário para reproduzir algo no celular.",
		Annotations: ro,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in waitIn) (*sdk.CallToolResult, *waitOut, error) {
		_, c, err := current()
		if err != nil {
			return nil, nil, err
		}
		timeout := 30 * time.Second
		if in.TimeoutSeconds > 0 {
			timeout = time.Duration(in.TimeoutSeconds * float64(time.Second))
		}
		timeout = min(timeout, control.MaxWait)
		page, err := c.Wait(ctx, store.Query{Since: in.Since, Levels: in.Levels, Limit: defaultLimit}, timeout)
		if err != nil {
			return nil, nil, err
		}
		return nil, &waitOut{Events: compactAll(page.Events, maxStackLogs), NextCursor: page.NextCursor, TimedOut: len(page.Events) == 0}, nil
	})
}
