package session

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLifecycle(t *testing.T) {
	t.Setenv("MOBDEV_HOME", t.TempDir())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
		}
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port

	alive := &Session{ID: NewID(), TargetPort: 5050, ControlPort: port, ControlToken: "tok"}
	if err := alive.Save(); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(Dir(alive.ID), "session.json")); fi.Mode().Perm() != 0o600 {
			t.Fatalf("permissão %v", fi.Mode().Perm())
		}
	}
	SetCurrent(alive.ID)
	dead := &Session{ID: alive.ID + "x", TargetPort: 4200, ControlPort: 1, ControlToken: "tok"}
	dead.Save()

	if cur, err := Current(); err != nil || cur.ID != alive.ID {
		t.Fatalf("current %v %v", cur, err)
	}
	if FindByPort(5050) == nil || FindByPort(4200) != nil {
		t.Fatal("FindByPort")
	}
	Cleanup()
	if l := List(); len(l) != 1 || l[0].ID != alive.ID {
		t.Fatalf("órfã não foi limpa: %+v", l)
	}
	alive.End()
	if _, err := Current(); err != ErrNoSession {
		t.Fatalf("esperava ErrNoSession, veio %v", err)
	}
}
