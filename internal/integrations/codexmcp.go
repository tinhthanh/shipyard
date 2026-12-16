package integrations

import (
	"fmt"
	"strconv"
	"strings"
)

// Codex's [mcp_servers.berth] follows berthd when it moves (the fork's).
//
// installCodexMCP wrote the table once and left it alone after, so a
// config.toml written for a berthd installed elsewhere before (an app's
// own copy that is no longer the service's program, say) kept running
// `berthd mcp` from that old build, while Claude Code's and Gemini's JSON
// settings were pointed at the new one (installMCP). A table whose command
// is another berthd is now pointed at bin; a command of the user's own is
// left as it is.

// repointCodexMCP sets [mcp_servers.berth]'s command in config.toml (before
// is what it holds) to bin, when the command there is another berthd.
func repointCodexMCP(f files, rel string, before []byte, bin string) (bool, error) {
	after, ok := codexMCPCommand(string(before), bin)
	if !ok {
		return false, nil
	}
	if err := f.backup(rel, before); err != nil {
		return false, err
	}
	return true, f.write(rel, []byte(after), 0o600)
}

// codexMCPCommand is config with [mcp_servers.berth]'s command set to bin,
// and whether that changed it: only when the command there is another
// berthd.
func codexMCPCommand(config, bin string) (string, bool) {
	lines := strings.SplitAfter(config, "\n")
	in := false
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			in = t == "[mcp_servers.berth]"
			continue
		}
		if !in {
			continue
		}
		key, val, ok := strings.Cut(t, "=")
		if !ok || strings.TrimSpace(key) != "command" {
			continue
		}
		cur, err := strconv.Unquote(strings.TrimSpace(val))
		if err != nil || cur == bin || !mcpBin(cur) {
			return config, false
		}
		end := ""
		if strings.HasSuffix(line, "\n") {
			end = "\n"
		}
		lines[i] = fmt.Sprintf("command = %q", bin) + end
		return strings.Join(lines, ""), true
	}
	return config, false
}
