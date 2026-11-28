package mcp

import (
	"context"
	"errors"
	"fmt"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/willGabriell/mobdev/internal/control"
	"github.com/willGabriell/mobdev/internal/session"
)

type startIn struct {
	Port      int  `json:"port" jsonschema:"porta do dev server local (ex.: 5173, 4200)"`
	Tunnel    bool `json:"tunnel,omitempty" jsonschema:"abre um túnel HTTPS com o cloudflared (acesso fora da rede local e contexto seguro)"`
	AllowEval bool `json:"allowEval,omitempty" jsonschema:"permite eval_on_device (executar JavaScript na página do usuário). Desligado por padrão."`
}

type sessionOut struct {
	ID             string   `json:"id"`
	Reused         bool     `json:"reused"`
	TargetPort     int      `json:"targetPort"`
	LocalURLs      []string `json:"localUrls"`
	PublicURL      string   `json:"publicUrl"`
	EventsPath     string   `json:"eventsPath"`
	MessageForUser string   `json:"messageForUser"`
}

type statusOut struct {
	Active  bool            `json:"active"`
	Hint    string          `json:"hint,omitempty"`
	Session *sessionOut     `json:"session,omitempty"`
	Runtime *control.Status `json:"runtime,omitempty"`
}

type stopOut struct {
	OK      bool   `json:"ok"`
	Stopped string `json:"stopped"`
}

func messageForUser(s *session.Session) string {
	if s.PublicURL != "" {
		return fmt.Sprintf("Abra no celular: %s (funciona em qualquer rede). Para ver o QR code, rode `mobdev start %d` no terminal.",
			s.PublicURL, s.TargetPort)
	}
	u := ""
	if len(s.LocalURLs) > 0 {
		u = s.LocalURLs[0]
	}
	return fmt.Sprintf("Abra no celular: %s (o celular precisa estar na mesma rede Wi-Fi). Para ver o QR code, rode `mobdev start %d` no terminal.",
		u, s.TargetPort)
}

func sessionView(s *session.Session, reused bool) *sessionOut {
	return &sessionOut{
		ID: s.ID, Reused: reused, TargetPort: s.TargetPort, LocalURLs: s.LocalURLs,
		PublicURL: s.PublicURL, EventsPath: s.EventsPath, MessageForUser: messageForUser(s),
	}
}

func (s *Server) sessionTools(srv *sdk.Server) {
	sdk.AddTool(srv, &sdk.Tool{
		Name: "start_session",
		Description: "Sobe uma sessão do mobdev na frente do dev server (ou reaproveita a existente na mesma porta). " +
			"Repasse messageForUser ao usuário para ele abrir a página no celular.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in startIn) (*sdk.CallToolResult, *sessionOut, error) {
		if in.Port <= 0 || in.Port > 65535 {
			return nil, nil, errors.New("port inválida")
		}
		if s.opts.Start == nil {
			return nil, nil, errors.New("start_session indisponível neste servidor")
		}
		sess, reused, err := s.opts.Start(ctx, StartRequest(in))
		if err != nil {
			return nil, nil, err
		}
		return nil, sessionView(sess, reused), nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "stop_session",
		Description: "Encerra a sessão ativa do mobdev (proxy, túnel e captura). O events.jsonl é mantido.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, *stopOut, error) {
		sess, _, err := current()
		if err != nil {
			return nil, nil, err
		}
		if err := sess.Stop(); err != nil {
			return nil, nil, err
		}
		return nil, &stopOut{OK: true, Stopped: sess.ID}, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "get_status",
		Description: "Estado da sessão: uptime, aparelhos conectados, total de eventos, lastSeq (cursor atual) e diagnósticos de ambiente.",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, *statusOut, error) {
		sess, c, err := current()
		if err != nil {
			return nil, &statusOut{Active: false, Hint: errNoSession.Error()}, nil
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		st, err := c.Status(ctx)
		if err != nil {
			return nil, nil, err
		}
		return nil, &statusOut{Active: true, Session: sessionView(sess, false), Runtime: &st}, nil
	})
}
