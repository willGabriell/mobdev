package session

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// StartBackground executa exe com args como daemon desacoplado do terminal e espera
// a sessão id ficar pronta (session.json gravado e API de controle respondendo).
func StartBackground(exe string, args []string, id string, timeout time.Duration) (*Session, error) {
	if err := os.MkdirAll(Dir(id), 0o700); err != nil {
		return nil, err
	}
	logPath := filepath.Join(Dir(id), "daemon.log")
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer logf.Close()

	cmd := exec.Command(exe, args...)
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = detachAttrs()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	deadline := time.After(timeout)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return nil, fmt.Errorf("o daemon terminou antes de ficar pronto (%v):\n%s", err, tail(logPath))
		case <-deadline:
			_ = cmd.Process.Kill()
			return nil, fmt.Errorf("o daemon não ficou pronto em %s:\n%s", timeout, tail(logPath))
		case <-tick.C:
			if s, err := Load(id); err == nil && s.Alive() {
				return s, nil
			}
		}
	}
}

func tail(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > 15 {
		lines = lines[len(lines)-15:]
	}
	return strings.Join(lines, "\n")
}

// Kill encerra o processo do daemon à força.
func (s *Session) Kill() error {
	p, err := os.FindProcess(s.PID)
	if err != nil {
		return err
	}
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}
