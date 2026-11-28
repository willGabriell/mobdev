package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/willGabriell/mobdev/internal/control"
	"github.com/willGabriell/mobdev/internal/hub"
	"github.com/willGabriell/mobdev/internal/store"
)

func deviceNames(ctx context.Context, c *control.Client) map[string]string {
	names := map[string]string{}
	devs, _ := c.Devices(ctx)
	for _, d := range devs {
		if d.UserAgent != "" {
			names[d.ID] = d.Name
		}
	}
	return names
}

func nameOf(names map[string]string, id string) string {
	if n, ok := names[id]; ok {
		return n
	}
	if id == "" {
		return "mobdev"
	}
	return id
}

func (a *app) logsCmd() *cobra.Command {
	var (
		q         store.Query
		levels    string
		types     string
		follow    bool
		lastError bool
		noColor   bool
		sessionID string
	)
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Lê os eventos da sessão (com cursor, filtros e --follow)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, c, err := connect(sessionID)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			q.Levels = splitCSV(levels)
			q.Types = splitCSV(types)
			color := !a.json && useColor(a.stdout, noColor)

			if lastError {
				le, err := c.LastError(ctx, q.DeviceID)
				if err != nil {
					return err
				}
				if a.json {
					return json.NewEncoder(a.stdout).Encode(le)
				}
				if le.Event == nil {
					fmt.Fprintln(a.stdout, "Nenhum erro registrado.")
					return nil
				}
				names := deviceNames(ctx, c)
				fmt.Fprintln(a.stdout, formatEvent(*le.Event, nameOf(names, le.Event.DeviceID), color))
				return nil
			}

			if follow {
				return a.follow(ctx, c, q, cmd.Flags().Changed("since"), color)
			}

			page, err := c.Events(ctx, q)
			if err != nil {
				return err
			}
			if a.json {
				return json.NewEncoder(a.stdout).Encode(page)
			}
			names := deviceNames(ctx, c)
			for _, e := range page.Events {
				fmt.Fprintln(a.stdout, formatEvent(e, nameOf(names, e.DeviceID), color))
			}
			fmt.Fprintf(a.stderr, "próximo cursor: %d (use --since %d)\n", page.NextCursor, page.NextCursor)
			return nil
		},
	}
	f := cmd.Flags()
	f.Int64Var(&q.Since, "since", 0, "só eventos com seq maior que N (cursor)")
	f.IntVar(&q.Limit, "limit", store.DefaultLimit, fmt.Sprintf("máximo de eventos (até %d)", store.MaxLimit))
	f.StringVar(&levels, "level", "", "níveis separados por vírgula: debug,log,info,warn,error")
	f.StringVar(&types, "type", "", "tipos separados por vírgula: console,error,network,...")
	f.StringVar(&q.DeviceID, "device", "", "id do aparelho")
	f.StringVar(&q.Contains, "contains", "", "texto contido na mensagem")
	f.BoolVar(&follow, "follow", false, "fica esperando eventos novos (sem --since, só os novos)")
	f.BoolVar(&lastError, "last-error", false, "mostra o erro mais recente com a stack completa")
	f.BoolVar(&noColor, "no-color", false, "desliga as cores")
	f.StringVar(&sessionID, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}

func (a *app) follow(ctx context.Context, c *control.Client, q store.Query, sinceSet, color bool) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	if !sinceSet {
		st, err := c.Status(ctx)
		if err != nil {
			return err
		}
		q.Since = st.LastSeq
	}
	names := deviceNames(ctx, c)
	enc := json.NewEncoder(a.stdout)
	for ctx.Err() == nil {
		page, err := c.Wait(ctx, q, 30*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		for _, e := range page.Events {
			if a.json {
				_ = enc.Encode(e)
				continue
			}
			if _, ok := names[e.DeviceID]; !ok || e.Type == "hello" {
				names = deviceNames(ctx, c)
			}
			fmt.Fprintln(a.stdout, formatEvent(e, nameOf(names, e.DeviceID), color))
		}
		q.Since = page.NextCursor
	}
	return nil
}

func splitCSV(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// deviceOut é a visão de um aparelho no comando devices.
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

func (a *app) devicesCmd() *cobra.Command {
	var sessionID string
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "Lista os aparelhos da sessão",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, c, err := connect(sessionID)
			if err != nil {
				return err
			}
			devs, err := c.Devices(cmd.Context())
			if err != nil {
				return err
			}
			out := make([]deviceOut, 0, len(devs))
			for _, d := range devs {
				out = append(out, deviceOut{
					ID: d.ID, Name: d.Name, UserAgent: d.UserAgent, Viewport: d.Viewport,
					IsSecureContext: d.IsSecureContext, Connected: d.Connected, LastSeen: d.LastSeen, PageURL: d.PageURL,
				})
			}
			if a.json {
				return json.NewEncoder(a.stdout).Encode(map[string]any{"devices": out})
			}
			if len(out) == 0 {
				fmt.Fprintln(a.stdout, "Nenhum aparelho conectou ainda.")
				return nil
			}
			tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNOME\tVIEWPORT\tSEGURO\tCONECTADO\tVISTO")
			for _, d := range out {
				fmt.Fprintf(tw, "%s\t%s\t%.0fx%.0f\t%v\t%v\t%s\n", d.ID, d.Name, d.Viewport.Width, d.Viewport.Height,
					yesNo(d.IsSecureContext), yesNo(d.Connected), d.LastSeen.Local().Format("15:04:05"))
			}
			return tw.Flush()
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "id da sessão (padrão: a atual)")
	return cmd
}

func yesNo(b bool) string {
	if b {
		return "sim"
	}
	return "não"
}
