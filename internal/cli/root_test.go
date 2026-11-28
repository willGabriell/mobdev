package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestVersionJSON(t *testing.T) {
	var out bytes.Buffer
	code := run(BuildInfo{Version: "dev", Commit: "abc", Date: "d"}, []string{"version", "--json"}, &out, &out)
	if code != 0 {
		t.Fatalf("code = %d, out = %s", code, out.String())
	}
	var got BuildInfo
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Version != "dev" || got.Commit != "abc" {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestHelpListsCommands(t *testing.T) {
	var out bytes.Buffer
	run(BuildInfo{}, []string{"--help"}, &out, &out)
	for _, c := range []string{"start", "stop", "status", "logs", "devices", "eval", "reload", "mcp", "version"} {
		if !strings.Contains(out.String(), c) {
			t.Errorf("help sem %q", c)
		}
	}
}
