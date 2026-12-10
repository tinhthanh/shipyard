package box

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// putTranscript writes Claude's transcript of sid in workDir under account.
func putTranscript(t *testing.T, account, workDir, sid string, mod time.Time) {
	t.Helper()
	folder := claudeFolders(account, workDir)[0]
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, sid+".jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func accountHome(t *testing.T) (home, std, work, other string) {
	t.Helper()
	home = t.TempDir()
	std = filepath.Join(home, ".claude")
	work = filepath.Join(home, ".berth", "accounts", "claude", "work")
	other = filepath.Join(home, ".berth", "accounts", "claude", "other")
	for _, d := range []string{std, work, other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return home, std, work, other
}

const testSID = "156ceff6-6651-4048-b5ed-6f53ae5d4bbf"

// After a reboot the session's account is gone with tmux: the conversation
// is found in the account folder its transcript is in.
func TestResolveClaudeAccountFindsTheTranscript(t *testing.T) {
	home, _, work, _ := accountHome(t)
	conv, wt := t.TempDir(), t.TempDir()
	putTranscript(t, work, wt, testSID, time.Now())

	a := resolveClaudeAccount(home, conv, wt, testSID)
	if !a.found || a.dir != work || a.isDefault {
		t.Fatalf("got %+v, want %s", a, work)
	}
	cmd, env := a.apply("claude -p", nil)
	if cmd != "claude -p" || len(env) != 1 || env[0] != "CLAUDE_CONFIG_DIR="+work {
		t.Fatalf("apply: %q %q", cmd, env)
	}
}

func TestResolveClaudeAccountDefault(t *testing.T) {
	home, std, _, _ := accountHome(t)
	conv, wt := t.TempDir(), t.TempDir()
	putTranscript(t, std, wt, testSID, time.Now())

	a := resolveClaudeAccount(home, conv, wt, testSID)
	if !a.isDefault {
		t.Fatalf("got %+v, want the default account", a)
	}
	// The default account is the variable unset, so the box's pick doesn't
	// set it again.
	if cmd, _ := a.apply("claude -p", nil); !strings.HasPrefix(cmd, "env -u CLAUDE_CONFIG_DIR ") {
		t.Fatalf("apply: %q", cmd)
	}
}

// Switching accounts leaves a copy in each: the kept account wins when it
// has the transcript, else the newest copy does.
func TestResolveClaudeAccountPrefersKeptThenNewest(t *testing.T) {
	home, _, work, other := accountHome(t)
	conv, wt := t.TempDir(), t.TempDir()
	putTranscript(t, work, wt, testSID, time.Now().Add(-time.Hour))
	putTranscript(t, other, wt, testSID, time.Now())

	a := resolveClaudeAccount(home, conv, wt, testSID)
	if a.dir != other {
		t.Fatalf("no record: got %+v, want the newest, %s", a, other)
	}

	writeKeptAccount(conv, keptAccount{Agent: "claude", Dir: work})
	if a = resolveClaudeAccount(home, conv, wt, testSID); a.dir != work {
		t.Fatalf("kept: got %+v, want %s", a, work)
	}

	// Kept, but its copy is gone: the one there is.
	if err := os.RemoveAll(filepath.Join(work, "projects")); err != nil {
		t.Fatal(err)
	}
	if a = resolveClaudeAccount(home, conv, wt, testSID); a.dir != other {
		t.Fatalf("kept without it: got %+v, want %s", a, other)
	}
}

func TestResolveClaudeAccountNowhere(t *testing.T) {
	home, _, _, _ := accountHome(t)
	a := resolveClaudeAccount(home, t.TempDir(), t.TempDir(), testSID)
	if a.found || !a.missing || a.looked != 3 {
		t.Fatalf("got %+v, want missing after 3 accounts", a)
	}
	// It starts as it did; Claude Code's own error is then explained.
	if cmd, env := a.apply("claude -p", nil); cmd != "claude -p" || env != nil {
		t.Fatalf("apply: %q %q", cmd, env)
	}
	err := a.explain(launchFailed("claude", &LaunchFailure{Code: 1, Error: "No conversation found with session ID: " + testSID}))
	var f agentFailed
	if !errors.As(err, &f) || !strings.Contains(f.msg, "isn't in any of this box's 3 Claude accounts") {
		t.Fatalf("explain: %v", err)
	}
	other := launchFailed("claude", &LaunchFailure{Code: 1, Error: "bad flag"})
	if a.explain(other) != other {
		t.Fatal("explain changed an unrelated failure")
	}
}

func TestClaudeAccountForSkipsOtherAgents(t *testing.T) {
	conv := t.TempDir()
	noteConversation(conv, func(c *Conversation) { c.Agent = "codex" })
	a := claudeAccountFor(conv, t.TempDir(), testSID)
	if a.found {
		t.Fatalf("codex: got %+v, want none", a)
	}
	if cmd, env := a.apply("codex", nil); cmd != "codex" || env != nil {
		t.Fatalf("apply: %q %q", cmd, env)
	}
	noteConversation(conv, func(c *Conversation) { c.Agent = "claude" })
	if a := claudeAccountFor(conv, t.TempDir(), ""); a.found {
		t.Fatalf("no sid: got %+v, want none", a)
	}
}

func TestKeptAccountRoundTrip(t *testing.T) {
	conv := t.TempDir()
	keepAccountFile(conv, convAccount{dir: "/x/.claude", isDefault: true, found: true})
	if k, ok := readKeptAccount(conv); !ok || k.Dir != "" || k.Agent != "claude" {
		t.Fatalf("default: got %+v %v", k, ok)
	}
	keepAccountFile(conv, convAccount{dir: "/x/work", found: true})
	if k, _ := readKeptAccount(conv); k.Dir != "/x/work" {
		t.Fatalf("work: got %+v", k)
	}
}
