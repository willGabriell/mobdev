package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

func TestApplyConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mobdev.yaml")
	os.WriteFile(path, []byte("port: 5173\nproxyPort: 9000\ntunnelName: dev\nhostname: dev.exemplo.com\n"), 0o600)

	a := &app{}
	cmd := a.startCmd()
	cmd.Flags().Set("hostname", "outro.exemplo.com") // flag vence o arquivo
	var o startOpts
	o.hostname = "outro.exemplo.com"
	if err := applyConfig(cmd, &o, path); err != nil {
		t.Fatal(err)
	}
	if o.targetPort != 5173 || o.proxyPort != 9000 || !o.proxyPortSet || o.tunnelName != "dev" || o.hostname != "outro.exemplo.com" {
		t.Fatalf("%+v", o)
	}
	if err := applyConfig(&cobra.Command{}, &o, filepath.Join(t.TempDir(), "nao-existe.yaml")); err != nil {
		t.Fatal("arquivo ausente não é erro")
	}
	args := daemonArgs(o)
	want := []string{"start", "5173", "--daemon", "--session-id", "", "--proxy-port", "9000", "--tunnel-name", "dev", "--hostname", "outro.exemplo.com"}
	if len(args) != len(want) {
		t.Fatalf("args %v", args)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args %v", args)
		}
	}
}
