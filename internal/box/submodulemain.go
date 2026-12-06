package box

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// submoduleMain puts a submodule's checkout where git puts its git
// directory. In a submodule, `git worktree list` names the main worktree
// by its git directory (<parent>/.git/modules/<name>), not the folder its
// files are in, so the main row opened, ran agents in and showed a folder
// nobody works in. Git keeps that folder as the git directory's
// core.worktree; the main worktree is moved there when it is one.
func submoduleMain(all []Worktree, repo string) []Worktree {
	if len(all) == 0 || !all[0].Main || samePath(all[0].Path, repo) {
		return all
	}
	gitDir := all[0].Path
	// A checkout has a .git of its own; a git directory does not.
	if _, err := os.Stat(filepath.Join(gitDir, ".git")); err == nil {
		return all
	}
	dir := coreWorktree(gitDir)
	if dir == "" {
		return all
	}
	for _, w := range all[1:] {
		if samePath(w.Path, dir) {
			return all
		}
	}
	all[0].Path = dir
	all[0].Name = filepath.Base(dir)
	return all
}

// coreWorktree is core.worktree in a git directory's config, made
// absolute (git writes it relative to the git directory), when that
// folder exists.
func coreWorktree(gitDir string) string {
	f, err := os.Open(filepath.Join(gitDir, "config"))
	if err != nil {
		return ""
	}
	defer f.Close()
	core := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			core = strings.EqualFold(strings.Trim(line, "[] \t"), "core")
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !core || !ok || !strings.EqualFold(strings.TrimSpace(key), "worktree") {
			continue
		}
		dir := strings.Trim(strings.TrimSpace(value), `"`)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(gitDir, dir)
		}
		dir = filepath.Clean(dir)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		return ""
	}
	return ""
}
