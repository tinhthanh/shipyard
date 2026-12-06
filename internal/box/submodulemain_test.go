package box

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A submodule added as a location has its own folder as the main
// checkout, not the git directory under the parent's .git/modules, and so
// does a worktree of it added as a location of its own.
func TestASubmodulesMainCheckoutIsItsFolder(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "protocol.file.allow=always"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	src := filepath.Join(root, "acme-src")
	os.MkdirAll(src, 0o755)
	run(src, "init", "-q", "-b", "main")
	run(src, "commit", "-q", "--allow-empty", "-m", "init")
	kb := filepath.Join(root, "kb")
	os.MkdirAll(kb, 0o755)
	run(kb, "init", "-q", "-b", "main")
	run(kb, "submodule", "add", "-q", src, "libs/acme")
	sub := filepath.Join(kb, "libs", "acme")
	feat := filepath.Join(kb, "libs", "acme-feat")
	run(sub, "worktree", "add", "-q", "-b", "feat", feat)

	ctx := context.Background()
	l := NewLocations(filepath.Join(t.TempDir(), "locations.json"))
	for name, dir := range map[string]string{"acme": sub, "acme-feat": feat} {
		if _, err := l.Add(ctx, name, dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"acme", "acme-feat"} {
		loc, err := l.Get(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if len(loc.Worktrees) != 2 {
			t.Fatalf("%s: worktrees = %+v", name, loc.Worktrees)
		}
		main, other := loc.Worktrees[0], loc.Worktrees[1]
		if !main.Main || main.Path != sub || main.Name != "acme" {
			t.Errorf("%s: main = %+v, want %s", name, main, sub)
		}
		if other.Path != feat {
			t.Errorf("%s: second worktree = %+v, want %s", name, other, feat)
		}
	}
}

// An ordinary repository's main worktree is left as git says.
func TestSubmoduleMainLeavesOrdinaryReposAlone(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	in := []Worktree{{Name: "x", Path: repo, Main: true}}
	if got := submoduleMain(in, filepath.Join(repo, "elsewhere")); got[0].Path != repo {
		t.Fatalf("main moved to %s", got[0].Path)
	}
}
