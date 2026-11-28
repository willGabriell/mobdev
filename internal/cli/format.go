package cli

import (
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strings"

	"golang.org/x/term"

	"github.com/willGabriell/mobdev/internal/store"
)

const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
	ansiGray   = "\x1b[90m"
	ansiBold   = "\x1b[1m"
)

// useColor decide se a saída terá cor: só em TTY e sem --no-color / NO_COLOR.
func useColor(w io.Writer, noColor bool) bool {
	if noColor || os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return false
	}
	enableVT(f)
	return true
}

func levelColor(level string) string {
	switch level {
	case "error":
		return ansiRed
	case "warn":
		return ansiYellow
	case "info":
		return ansiCyan
	case "debug":
		return ansiGray
	}
	return ""
}

// formatEvent produz "HH:MM:SS [iPhone Safari] ERROR mensagem" (+ stack indentada).
func formatEvent(e store.Event, device string, color bool) string {
	label := strings.ToUpper(e.Level)
	if label == "" || e.Type != "console" {
		label = strings.ToUpper(e.Type)
		if (e.Level == "error" || e.Level == "warn") && e.Type != e.Level {
			label += "/" + strings.ToUpper(e.Level)
		}
	}
	msg := e.Message
	if e.Type == "hello" {
		msg = "conectado: " + e.PageURL
	}
	var b strings.Builder
	ts := e.Ts.Local().Format("15:04:05")
	c := levelColor(e.Level)
	if color {
		fmt.Fprintf(&b, "%s%s%s [%s] %s%s%s%s %s", ansiGray, ts, ansiReset, device, c, ansiBold, label, ansiReset, msg)
	} else {
		fmt.Fprintf(&b, "%s [%s] %s %s", ts, device, label, msg)
	}
	if e.Stack != "" && (e.Level == "error" || e.Type == "error" || e.Type == "unhandledrejection") {
		for _, line := range strings.Split(strings.TrimRight(e.Stack, "\n"), "\n") {
			if strings.TrimSpace(line) == "" || strings.Contains(msg, strings.TrimSpace(line)) {
				continue
			}
			if color {
				b.WriteString("\n    " + ansiGray + strings.TrimSpace(line) + ansiReset)
			} else {
				b.WriteString("\n    " + strings.TrimSpace(line))
			}
		}
	}
	return b.String()
}

// localIPs lista os IPv4 privados da máquina, priorizando 192.168.x e 10.x.
func localIPs() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ip := ipn.IP.To4(); ip != nil && ip.IsPrivate() {
				out = append(out, ip.String())
			}
		}
	}
	rank := func(ip string) int {
		switch {
		case strings.HasPrefix(ip, "192.168."):
			return 0
		case strings.HasPrefix(ip, "10."):
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}
