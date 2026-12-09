package box

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cosscom/shipyard/internal/integrations"
	"github.com/cosscom/shipyard/internal/statefile"
)

// Which account a structured Claude conversation carries on with (the
// fork's).
//
// A session's account lives in its tmux environment (CLAUDE_CONFIG_DIR),
// which is gone when tmux is: after a reboot or the machine losing power.
// Started again, the conversation then ran on the box's or project's
// account for new sessions, and Claude Code, which keeps a transcript only
// under the account folder it ran in and looks for --resume only there,
// said "No conversation found with session ID" and exited.
//
// So each conversation folder keeps its account in account.json, and
// starting one again finds the account its transcript is in: the one kept,
// when the transcript is there, else whichever account folder on the box
// has it (the newest copy, when switching accounts left several). One whose
// transcript is in no account starts as it did, and when Claude Code can't
// find it, the error says the transcript is in none of the box's accounts.

const accountFileName = "account.json"

// keptAccount is a conversation's account.json. Dir is the folder
// CLAUDE_CONFIG_DIR named, "" for Claude Code's own (~/.claude).
type keptAccount struct {
	Agent string `json:"agent"`
	Dir   string `json:"dir"`
}

// convAccount is the account a conversation is started again with.
type convAccount struct {
	dir       string
	isDefault bool
	found     bool
	// missing is a transcript in no account folder: looked is how many.
	missing bool
	looked  int
}

// explain is err, a start that failed, saying why when Claude Code didn't
// find the conversation and no account has its transcript.
func (a convAccount) explain(err error) error {
	var f agentFailed
	if !a.missing || !errors.As(err, &f) || !strings.Contains(f.msg, "No conversation found") {
		return err
	}
	return agentFailed{f.msg + ". Its transcript isn't in any of this box's " + strconv.Itoa(a.looked) + " Claude accounts, so it can't be carried on: start a new session instead"}
}

// apply is command and env run on the account, or as they were when no
// account was found (not a Claude conversation, or none named yet).
func (a convAccount) apply(command string, env []string) (string, []string) {
	if !a.found {
		return command, env
	}
	return onAccount(command, env, a.dir, a.isDefault)
}

func readKeptAccount(convDir string) (keptAccount, bool) {
	raw, err := os.ReadFile(filepath.Join(convDir, accountFileName))
	if err != nil {
		return keptAccount{}, false
	}
	var k keptAccount
	if json.Unmarshal(raw, &k) != nil {
		return keptAccount{}, false
	}
	return k, true
}

func writeKeptAccount(convDir string, k keptAccount) {
	if convDir == "" {
		return
	}
	if raw, err := json.Marshal(k); err == nil {
		statefile.Write(filepath.Join(convDir, accountFileName), raw)
	}
}

// recordConversationAccount keeps the account sess's agent started on in
// its conversation folder convDir, from the session's environment.
func (b *Box) recordConversationAccount(ctx context.Context, sess Session, convDir string) {
	if convDir == "" || b.Sessions == nil {
		return
	}
	agent := firstNonEmpty(agentFor(sess), sess.Agent)
	key, ok := integrations.AccountVars[agent]
	if !ok {
		return
	}
	writeKeptAccount(convDir, keptAccount{Agent: agent, Dir: b.Sessions.EnvVar(ctx, sess, key)})
}

// keepAccount makes the account a conversation was started again with the
// session's (what its account chip and transcript read) and keeps it.
func (b *Box) keepAccount(ctx context.Context, sess Session, convDir string, a convAccount) {
	if !a.found {
		return
	}
	b.setSessionAccount(ctx, sess, a.dir, a.isDefault)
	keepAccountFile(convDir, a)
}

// keepAccountFile keeps a Claude account in conversation folder convDir.
func keepAccountFile(convDir string, a convAccount) {
	dir := a.dir
	if a.isDefault {
		dir = ""
	}
	writeKeptAccount(convDir, keptAccount{Agent: "claude", Dir: dir})
}

// claudeAccountFor is the account the Claude conversation in convDir, which
// worked in workDir, carries sid on with. Other agents, and a conversation
// with no sid yet, get none: they start as they did.
func claudeAccountFor(convDir, workDir, sid string) convAccount {
	meta, _ := readConversation(convDir)
	if sid == "" || (meta.Agent != "claude" && meta.Agent != "") {
		return convAccount{}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return convAccount{}
	}
	return resolveClaudeAccount(home, convDir, workDir, sid)
}

// resolveClaudeAccount finds the account folder in home whose transcript
// of sid in workDir a resume reads: the kept one when it has it, else the
// one with the newest copy.
func resolveClaudeAccount(home, convDir, workDir, sid string) convAccount {
	std := filepath.Join(home, ".claude")
	result := func(dir string) convAccount {
		return convAccount{dir: dir, isDefault: sameAccountDir(dir, std), found: true}
	}
	var dirs []string
	if k, ok := readKeptAccount(convDir); ok {
		kept := std
		if k.Dir != "" {
			kept = integrations.ExpandAccountDir(home, k.Dir)
		}
		if kept != "" {
			if claudeFile(kept, workDir, sid) != "" {
				return result(kept)
			}
			dirs = append(dirs, kept)
		}
	}
	dirs = append(dirs, std)
	for _, a := range integrations.Accounts(home, "claude") {
		dirs = append(dirs, a.Dir)
	}
	best, newest := "", time.Time{}
	seen := map[string]bool{}
	for _, d := range dirs {
		d = filepath.Clean(d)
		if seen[d] {
			continue
		}
		seen[d] = true
		path := claudeFile(d, workDir, sid)
		if path == "" {
			continue
		}
		if st, err := os.Stat(path); err == nil && (best == "" || st.ModTime().After(newest)) {
			best, newest = d, st.ModTime()
		}
	}
	if best == "" {
		return convAccount{missing: true, looked: len(seen)}
	}
	return result(best)
}
