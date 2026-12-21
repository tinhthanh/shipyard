package box

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A Claude chat the ledger forgot (a list that missed it a moment) and took
// back with no state is not listed as working for good: Claude is at its
// prompt, and its log says so.
func TestAClaudeChatTheLedgerForgotIsNotWorkingForGood(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("the stand-in Claude needs python3")
	}
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "claude"), []byte(fakeStreamClaude), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	exe, _ := os.Executable()
	states := &Turns{}
	c, bus := servedBox(t, func(b *Box) {
		b.Turns = states
		b.ConversationsDir = conversationsDir(t)
		b.AgentHost = []string{"env", "BERTH_TEST_AGENT_HOST=1", exe}
	})
	states.Attach(bus)
	repo := gitRepo(t)
	call(t, c, "POST", "/v1/locations", "", map[string]string{"name": "acme", "path": repo}, nil)
	var sess Session
	if status := call(t, c, "POST", "/v1/sessions", "", map[string]any{"location": "acme", "agent": "claude", "driver": "claude", "prompt": "hello"}, &sess); status != 200 {
		t.Fatalf("start: %d", status)
	}
	t.Cleanup(func() { call(t, c, "DELETE", "/v1/sessions/"+sess.Name, "", nil, nil) })
	listed := func(what string, ok func(Session) bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			var list []Session
			call(t, c, "GET", "/v1/sessions", "", nil, &list)
			for _, s := range list {
				if s.Name == sess.Name && ok(s) {
					return
				}
			}
			if time.Now().After(deadline) {
				st, _ := states.State(sess.Name)
				t.Fatalf("%s never happened: %+v (turns %+v)", what, list, st)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	listed("the first turn's end", func(s Session) bool { return s.AgentState == "finished" })

	// A list that missed it: the ledger forgets it, its turns archived.
	states.Prune(nil)
	if _, ok := states.State(sess.Name); ok {
		t.Fatal("the ledger still has it")
	}
	listed("the forgotten chat back at its prompt", func(s Session) bool { return s.AgentState == "idle" })
}
