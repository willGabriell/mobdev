package proxy

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const tag = `<script src="/__mobdev/agent.js?k=KEY"></script>`

func newProxy(t *testing.T, target http.Handler) *httptest.Server {
	t.Helper()
	backend := httptest.NewServer(target)
	t.Cleanup(backend.Close)
	u, _ := url.Parse(backend.URL)
	p := httptest.NewServer(New(u, Options{DeviceKey: "KEY"}))
	t.Cleanup(p.Close)
	return p
}

func get(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func htmlHandler(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("ETag", `"abc"`)
		io.WriteString(w, body)
	}
}

func TestInjection(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"head", `<html><HEAD lang="x"><title>t</title></head><body></body></html>`,
			`<html><HEAD lang="x">` + tag + `<title>t</title></head><body></body></html>`},
		{"sem head", `<html><header></header><body class="a"><p>x</p></body></html>`,
			`<html><header></header><body class="a">` + tag + `<p>x</p></body></html>`},
		{"sem head e sem body", `<p>oi</p>`, tag + `<p>oi</p>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newProxy(t, htmlHandler(c.in))
			resp, body := get(t, p.URL)
			if body != c.want {
				t.Fatalf("body =\n%s\nwant\n%s", body, c.want)
			}
			if resp.Header.Get("ETag") != "" {
				t.Error("ETag não removido")
			}
			if resp.Header.Get("Content-Length") != strconv.Itoa(len(c.want)) {
				t.Errorf("Content-Length = %s", resp.Header.Get("Content-Length"))
			}
		})
	}
}

func TestJSONUntouched(t *testing.T) {
	const js = `{"head":"<head>"}`
	p := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `"j"`)
		io.WriteString(w, js)
	}))
	resp, body := get(t, p.URL)
	if body != js || resp.Header.Get("ETag") != `"j"` {
		t.Fatalf("json alterado: %q %v", body, resp.Header)
	}
}

func TestHostRewrittenAndAcceptEncodingRemoved(t *testing.T) {
	var gotHost, gotAE string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotAE = r.Host, r.Header.Get("Accept-Encoding")
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	p := httptest.NewServer(New(u, Options{}))
	defer p.Close()
	req, _ := http.NewRequest("GET", p.URL, nil)
	req.Host = "abc.trycloudflare.com"
	req.Header.Set("Accept-Encoding", "br")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotHost != u.Host {
		t.Errorf("Host = %q, want %q", gotHost, u.Host)
	}
	if gotAE == "br" {
		t.Errorf("Accept-Encoding do cliente repassado")
	}
}

func TestGzipTarget(t *testing.T) {
	// Alvo que comprime sempre, mesmo sem pedirem.
	p := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		io.WriteString(gz, "<head></head>")
		gz.Close()
	}))
	tr := &http.Transport{DisableCompression: true} // cliente não descomprime sozinho
	resp, err := (&http.Client{Transport: tr}).Get(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.Header.Get("Content-Encoding") != "" || string(b) != "<head>"+tag+"</head>" {
		t.Fatalf("encoding %q body %q", resp.Header.Get("Content-Encoding"), b)
	}
}

func TestWebSocketPassThrough(t *testing.T) {
	p := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		c.Write(r.Context(), typ, append([]byte("eco:"), msg...))
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(p.URL, "http")+"/hmr", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageText, []byte("oi")); err != nil {
		t.Fatal(err)
	}
	_, msg, err := c.Read(ctx)
	if err != nil || string(msg) != "eco:oi" {
		t.Fatalf("msg %q err %v", msg, err)
	}
}

func TestHTMLNotCached(t *testing.T) {
	var gotIMS string
	p := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIMS = r.Header.Get("If-Modified-Since")
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		io.WriteString(w, "<head></head>")
	}))
	req, _ := http.NewRequest("GET", p.URL, nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("If-Modified-Since", "Mon, 02 Jan 2006 15:04:05 GMT")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotIMS != "" {
		t.Error("If-Modified-Since repassado em navegação")
	}
	if resp.Header.Get("Last-Modified") != "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers de cache: %v", resp.Header)
	}
}

func TestRewriteCSP(t *testing.T) {
	cases := []struct{ name, in, want, nonce string }{
		{"script e connect", "script-src https://cdn.x; connect-src https://api.x; img-src *",
			"script-src https://cdn.x 'self'; connect-src https://api.x 'self' wss://h; img-src *", ""},
		{"só default-src", "default-src 'none'; style-src 'unsafe-inline'",
			"default-src 'none'; style-src 'unsafe-inline'; script-src 'self'; connect-src 'self' wss://h", ""},
		{"nonce", "script-src 'nonce-abc123' 'strict-dynamic'; object-src 'none'",
			"script-src 'nonce-abc123' 'strict-dynamic' 'self'; object-src 'none'", "abc123"},
		{"já tem self", "default-src 'self'", "default-src 'self'; script-src 'self'; connect-src 'self' wss://h", ""},
		{"sem restrição de script", "frame-ancestors 'none'", "frame-ancestors 'none'", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, nonce := rewriteCSP(c.in, "wss://h")
			if got != c.want || nonce != c.nonce {
				t.Fatalf("got  %q nonce %q\nwant %q nonce %q", got, nonce, c.want, c.nonce)
			}
		})
	}
}

func TestCSPHeaderAndNonceTag(t *testing.T) {
	p := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "script-src 'nonce-n0nc3'")
		io.WriteString(w, "<head></head>")
	}))
	req, _ := http.NewRequest("GET", p.URL, nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Host = "abc.trycloudflare.com"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), `<script nonce="n0nc3" src="/__mobdev/agent.js?k=KEY">`) {
		t.Fatalf("body %s", b)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp != "script-src 'nonce-n0nc3' 'self'" {
		t.Fatalf("csp %q", csp)
	}
}

func TestKeepCSP(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "script-src 'none'")
		io.WriteString(w, "<head></head>")
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	p := httptest.NewServer(New(u, Options{DeviceKey: "KEY", KeepCSP: true}))
	defer p.Close()
	resp, _ := get(t, p.URL)
	if resp.Header.Get("Content-Security-Policy") != "script-src 'none'" {
		t.Fatal("CSP alterado com KeepCSP")
	}
}

func TestRedirectRewrite(t *testing.T) {
	var backendPort string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/local":
			http.Redirect(w, r, "http://localhost:"+backendPort+"/login?x=1", http.StatusFound)
		case "/externo":
			http.Redirect(w, r, "https://accounts.exemplo.com/auth", http.StatusFound)
		}
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	backendPort = u.Port()
	p := httptest.NewServer(New(u, Options{}))
	defer p.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for path, want := range map[string]string{
		"/local":   "https://abc.trycloudflare.com/login?x=1",
		"/externo": "https://accounts.exemplo.com/auth",
	} {
		req, _ := http.NewRequest("GET", p.URL+path, nil)
		req.Host = "abc.trycloudflare.com"
		req.Header.Set("X-Forwarded-Proto", "https")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("%s: Location %q, want %q", path, got, want)
		}
	}
}
