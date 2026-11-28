// Package proxy implementa o proxy reverso que injeta o agent.js nas páginas HTML.
package proxy

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Options configura o proxy.
type Options struct {
	// DeviceKey vai na query da tag injetada e autentica o WebSocket dos aparelhos.
	DeviceKey string
	// KeepCSP desliga o ajuste do Content-Security-Policy.
	KeepCSP bool
}

var (
	headRe = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	bodyRe = regexp.MustCompile(`(?i)<body(\s[^>]*)?>`)
)

// New devolve um handler que repassa tudo para target e injeta o agent.js em respostas HTML.
func New(target *url.URL, opts Options) http.Handler {
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target) // também troca o Host para o do alvo
			pr.Out.Header.Del("Accept-Encoding")
			// HTML em cache tem a deviceKey de uma sessão antiga: força o alvo a mandar o HTML de novo.
			if strings.Contains(pr.In.Header.Get("Accept"), "text/html") {
				pr.Out.Header.Del("If-None-Match")
				pr.Out.Header.Del("If-Modified-Since")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			rewriteLocation(resp, target)
			return modifyHTML(resp, opts)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if p := r.Header.Get("X-Forwarded-Proto"); p == "https" || p == "http" {
			scheme = p
		}
		ctx := context.WithValue(r.Context(), originKey{}, origin{scheme: scheme, host: r.Host})
		rp.ServeHTTP(w, r.WithContext(ctx))
	})
}

// origin é a origem pública por onde o aparelho acessou (antes de trocarmos o Host).
type origin struct{ scheme, host string }

type originKey struct{}

func originOf(resp *http.Response) (origin, bool) {
	o, ok := resp.Request.Context().Value(originKey{}).(origin)
	return o, ok && o.host != ""
}

// rewriteLocation troca redirects para localhost:<porta-alvo> pela origem pública.
func rewriteLocation(resp *http.Response, target *url.URL) {
	loc := resp.Header.Get("Location")
	o, ok := originOf(resp)
	if loc == "" || !ok {
		return
	}
	u, err := url.Parse(loc)
	if err != nil || u.Host == "" {
		return
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1", target.Hostname():
	default:
		return
	}
	if u.Port() != target.Port() {
		return
	}
	u.Scheme, u.Host = o.scheme, o.host
	resp.Header.Set("Location", u.String())
}

func isHTML(resp *http.Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	return strings.HasPrefix(ct, "text/html")
}

func modifyHTML(resp *http.Response, opts Options) error {
	if !isHTML(resp) || resp.Request.Method == http.MethodHead ||
		resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified ||
		resp.StatusCode == http.StatusPartialContent {
		return nil
	}
	var r io.Reader = resp.Body
	switch strings.ToLower(resp.Header.Get("Content-Encoding")) {
	case "":
	case "gzip":
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return err
		}
		r = gz
	default:
		return nil // codificação que não sabemos abrir: repassa intacto
	}
	body, err := io.ReadAll(r)
	resp.Body.Close()
	if err != nil {
		return err
	}
	nonce := ""
	if !opts.KeepCSP {
		wsOrigin := ""
		if o, ok := originOf(resp); ok {
			wsOrigin = "ws://" + o.host
			if o.scheme == "https" {
				wsOrigin = "wss://" + o.host
			}
		}
		if vals := resp.Header.Values("Content-Security-Policy"); len(vals) > 0 {
			out := make([]string, len(vals))
			for i, v := range vals {
				var n string
				out[i], n = rewriteCSP(v, wsOrigin)
				if nonce == "" {
					nonce = n
				}
			}
			resp.Header["Content-Security-Policy"] = out
		}
	}
	nonceAttr := ""
	if nonce != "" {
		nonceAttr = ` nonce="` + nonce + `"`
	}
	tag := fmt.Sprintf(`<script%s src="/__mobdev/agent.js?k=%s"></script>`, nonceAttr, url.QueryEscape(opts.DeviceKey))
	body = inject(body, tag)

	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("ETag")
	resp.Header.Del("Last-Modified")
	resp.Header.Set("Cache-Control", "no-store")
	return nil
}

// inject coloca tag logo após <head>, senão após <body>, senão no início do documento.
func inject(html []byte, tag string) []byte {
	for _, re := range []*regexp.Regexp{headRe, bodyRe} {
		if loc := re.FindIndex(html); loc != nil {
			out := make([]byte, 0, len(html)+len(tag))
			out = append(out, html[:loc[1]]...)
			out = append(out, tag...)
			return append(out, html[loc[1]:]...)
		}
	}
	return append([]byte(tag), html...)
}
