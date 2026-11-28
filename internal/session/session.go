// Package session cuida dos arquivos da sessão em ~/.mobdev e do daemon em background.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrNoSession indica que não há sessão ativa.
var ErrNoSession = errors.New("nenhuma sessão ativa (rode `mobdev start <porta>`)")

// Session é o conteúdo de session.json.
type Session struct {
	ID           string    `json:"id"`
	PID          int       `json:"pid"`
	TargetPort   int       `json:"targetPort"`
	ProxyPort    int       `json:"proxyPort"`
	LocalURLs    []string  `json:"localUrls"`
	PublicURL    string    `json:"publicUrl"`
	ControlPort  int       `json:"controlPort"`
	ControlToken string    `json:"controlToken"`
	DeviceKey    string    `json:"deviceKey"`
	StartedAt    time.Time `json:"startedAt"`
	EventsPath   string    `json:"eventsPath"`
	AllowEval    bool      `json:"allowEval"`
}

// Home é ~/.mobdev, ou $MOBDEV_HOME se definido (usado nos testes).
func Home() string {
	if h := os.Getenv("MOBDEV_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".mobdev")
}

// Dir é a pasta da sessão.
func Dir(id string) string { return filepath.Join(Home(), "sessions", id) }

// NewID gera um id ordenável por data.
func NewID() string { return time.Now().Format("20060102-150405") + "-" + RandomHex(2) }

// RandomHex devolve n bytes aleatórios em hex.
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func file(id string) string { return filepath.Join(Dir(id), "session.json") }

// Save grava session.json com permissão 0600 (escrita atômica).
func (s *Session) Save() error {
	if err := os.MkdirAll(Dir(s.ID), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := file(s.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file(s.ID))
}

// Load lê a sessão pelo id.
func Load(id string) (*Session, error) {
	b, err := os.ReadFile(file(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("sessão %q não encontrada ou encerrada", id)
	}
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// SetCurrent aponta ~/.mobdev/current para id.
func SetCurrent(id string) error {
	if err := os.MkdirAll(Home(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(Home(), "current"), []byte(id), 0o600)
}

// Current devolve a sessão ativa (ErrNoSession se não houver).
func Current() (*Session, error) {
	b, err := os.ReadFile(filepath.Join(Home(), "current"))
	if err != nil {
		return nil, ErrNoSession
	}
	s, err := Load(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, ErrNoSession
	}
	return s, nil
}

// Get devolve a sessão pelo id, ou a atual se id for vazio.
func Get(id string) (*Session, error) {
	if id == "" {
		return Current()
	}
	return Load(id)
}

// List devolve as sessões com session.json (não encerradas).
func List() []*Session {
	entries, _ := os.ReadDir(filepath.Join(Home(), "sessions"))
	var out []*Session
	for _, e := range entries {
		if s, err := Load(e.Name()); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// End marca a sessão como encerrada. O events.jsonl continua na pasta.
func (s *Session) End() {
	_ = os.Rename(file(s.ID), filepath.Join(Dir(s.ID), "session.ended.json"))
	if cur, err := os.ReadFile(filepath.Join(Home(), "current")); err == nil && strings.TrimSpace(string(cur)) == s.ID {
		_ = os.Remove(filepath.Join(Home(), "current"))
	}
}

// Alive diz se o daemon da sessão responde na API de controle.
func (s *Session) Alive() bool {
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/status", s.ControlPort), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+s.ControlToken)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// Cleanup encerra sessões cujo daemon não responde mais (órfãs).
func Cleanup() {
	for _, s := range List() {
		if !s.Alive() {
			s.End()
		}
	}
}

// FindByPort devolve a sessão viva que aponta para a porta alvo, se houver.
func FindByPort(port int) *Session {
	for _, s := range List() {
		if s.TargetPort == port && s.Alive() {
			return s
		}
	}
	return nil
}

// Stop pede ao daemon para encerrar (POST /shutdown), mata o processo se ele não sair
// e marca a sessão como encerrada.
func (s *Session) Stop() error {
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/shutdown", s.ControlPort), nil)
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+s.ControlToken)
		if resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req); err == nil {
			resp.Body.Close()
			for i := 0; i < 50 && s.Alive(); i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	if s.Alive() {
		if err := s.Kill(); err != nil {
			return fmt.Errorf("não consegui encerrar o processo %d: %w", s.PID, err)
		}
	}
	s.End()
	return nil
}
