package integrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCodexMCPPointsAnotherBerthdAtThisOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	old := "/Users/acme/Library/Application Support/berth/bin/berthd"
	mine := "/Users/acme/.local/bin/berthd"
	body := "model = \"gpt\"\n\n[mcp_servers.berth]\ncommand = \"" + old + "\"\nargs = [\"mcp\"]\n\n[mcp_servers.other]\ncommand = \"/opt/other/berthd\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := InstallCodexMCP(path, mine)
	if err != nil || !changed {
		t.Fatalf("changed %v err %v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if want := strings.Replace(body, old, mine, 1); string(got) != want {
		t.Fatalf("config.toml =\n%s\nwant\n%s", got, want)
	}
	// Once it runs this berthd, there is nothing to change.
	if changed, err := InstallCodexMCP(path, mine); err != nil || changed {
		t.Fatalf("again: changed %v err %v", changed, err)
	}
}

func TestInstallCodexMCPKeepsTheUsersOwnCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := "[mcp_servers.berth]\ncommand = \"/usr/local/bin/my-wrapper\"\nargs = [\"mcp\"]\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := InstallCodexMCP(path, "/home/acme/.local/bin/berthd"); err != nil || changed {
		t.Fatalf("changed %v err %v", changed, err)
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Fatalf("config.toml = %s", got)
	}
}
