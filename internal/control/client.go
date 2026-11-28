package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/store"
)

// Client fala com a API de controle de uma sessão.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// NewClient cria um cliente para 127.0.0.1:port.
func NewClient(port int, token string) *Client {
	return &Client{
		BaseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		Token:   token,
		HTTP:    &http.Client{Timeout: MaxWait + 15*time.Second},
	}
}

// APIError é um erro devolvido pela API.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body, out any) error {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("sessão não responde: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if resp.StatusCode == http.StatusUnprocessableEntity && out != nil {
			_ = json.Unmarshal(b, out) // o aparelho respondeu ok=false; o corpo traz os detalhes
		}
		if e.Error == "" {
			e.Error = resp.Status
		}
		return &APIError{Status: resp.StatusCode, Message: e.Error}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// QueryValues converte uma Query nos parâmetros da API.
func QueryValues(q store.Query) url.Values {
	v := url.Values{}
	set := func(k string, n int64) {
		if n > 0 {
			v.Set(k, strconv.FormatInt(n, 10))
		}
	}
	set("since", q.Since)
	set("before", q.Before)
	set("limit", int64(q.Limit))
	if len(q.Levels) > 0 {
		v.Set("level", strings.Join(q.Levels, ","))
	}
	if len(q.Types) > 0 {
		v.Set("type", strings.Join(q.Types, ","))
	}
	if q.DeviceID != "" {
		v.Set("device", q.DeviceID)
	}
	if q.Contains != "" {
		v.Set("contains", q.Contains)
	}
	return v
}

// Status chama GET /status.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	err := c.do(ctx, http.MethodGet, "/status", nil, nil, &s)
	return s, err
}

// Devices chama GET /devices.
func (c *Client) Devices(ctx context.Context) ([]hub.Device, error) {
	var d []hub.Device
	err := c.do(ctx, http.MethodGet, "/devices", nil, nil, &d)
	return d, err
}

// Events chama GET /events.
func (c *Client) Events(ctx context.Context, q store.Query) (EventsPage, error) {
	var p EventsPage
	err := c.do(ctx, http.MethodGet, "/events", QueryValues(q), nil, &p)
	return p, err
}

// Wait chama GET /events/wait (long polling).
func (c *Client) Wait(ctx context.Context, q store.Query, timeout time.Duration) (EventsPage, error) {
	v := QueryValues(q)
	v.Set("timeout", strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64))
	var p EventsPage
	err := c.do(ctx, http.MethodGet, "/events/wait", v, nil, &p)
	return p, err
}

// Shutdown chama POST /shutdown.
func (c *Client) Shutdown(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/shutdown", nil, nil, nil)
}

// LastError chama GET /events/last-error.
func (c *Client) LastError(ctx context.Context, deviceID string) (LastError, error) {
	v := url.Values{}
	if deviceID != "" {
		v.Set("device", deviceID)
	}
	var le LastError
	err := c.do(ctx, http.MethodGet, "/events/last-error", v, nil, &le)
	return le, err
}

// Diagnostics chama GET /diagnostics.
func (c *Client) Diagnostics(ctx context.Context) ([]hub.Diagnostic, error) {
	var out struct {
		Diagnostics []hub.Diagnostic `json:"diagnostics"`
	}
	err := c.do(ctx, http.MethodGet, "/diagnostics", nil, nil, &out)
	return out.Diagnostics, err
}

func devicePath(deviceID, cmd string) string {
	if deviceID == "" {
		deviceID = "_"
	}
	return "/devices/" + url.PathEscape(deviceID) + "/" + cmd
}

// Command envia um comando a um aparelho (deviceID vazio = único conectado).
// Respostas com ok=false voltam com o erro do aparelho em CommandResponse.Error.
func (c *Client) Command(ctx context.Context, deviceID, cmd string, body any) (CommandResponse, error) {
	var out CommandResponse
	err := c.do(ctx, http.MethodPost, devicePath(deviceID, cmd), nil, body, &out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnprocessableEntity {
		return out, nil
	}
	return out, err
}
