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
