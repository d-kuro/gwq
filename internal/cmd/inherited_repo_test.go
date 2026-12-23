package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// git runs an alias in a linked worktree with GIT_DIR set to that worktree.
// These tests start gwq the same way.

func TestRemoveGlobal_InheritedGitDir(t *testing.T) {
	repo, feature := setupRemoveRepo(t)
	outsideBaseDir := filepath.Join(filepath.Dir(repo), "current")
	mustGit(t, repo, "worktree", "add", "-b", "current", outsideBaseDir)
	mustGit(t, repo, "worktree", "add", "-b", "feature", feature)
	t.Chdir(outsideBaseDir)
	t.Setenv("GIT_DIR", filepath.Join(repo, ".git", "worktrees", "current"))

	err := executeRemove(t, "-g", "current")
	if err == nil || !strings.Contains(err.Error(), "no worktree matches pattern") {
		t.Errorf("remove -g current error = %v, want no match", err)
	}

	if _, err := os.Stat(feature); err != nil {
		t.Errorf("remove -g current removed the feature worktree: %v", err)
	}
}

func TestExec_InheritedGitDir(t *testing.T) {
	repo, feature := setupRemoveRepo(t)
	current := filepath.Join(filepath.Dir(feature), "current")
	mustGit(t, repo, "worktree", "add", "-b", "current", current)
	mustGit(t, repo, "worktree", "add", "-b", "feature", feature)
	t.Chdir(current)
	t.Setenv("GIT_DIR", filepath.Join(repo, ".git", "worktrees", "current"))

	out := t.TempDir()
	shell := filepath.Join(out, "shell")
	t.Setenv("OUT", out)
	script := "#!/bin/sh\ngit symbolic-ref --short HEAD > \"$OUT/from-shell\"\n"
	if err := os.WriteFile(shell, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)

	err := executeRoot(t, "exec", "--stay", "feature", "--",
		"sh", "-c", `git symbolic-ref --short HEAD > "$OUT/from-command"`)
	if err != nil {
		t.Fatalf("exec error = %v", err)
	}

	for _, name := range []string{"from-command", "from-shell"} {
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if branch := strings.TrimSpace(string(got)); branch != "feature" {
			t.Errorf("%s: git reports branch %q, want feature", name, branch)
		}
	}
}

func TestIsWorktreeDirty_InheritedGitDir(t *testing.T) {
	repo, feature := setupRemoveRepo(t)
	mustGit(t, repo, "worktree", "add", "-b", "feature", feature)
	if err := os.WriteFile(filepath.Join(feature, "file"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, feature, "add", "file")
	mustGit(t, feature, "commit", "-m", "add file")
	t.Setenv("GIT_DIR", filepath.Join(repo, ".git"))

	dirty, err := isWorktreeDirty(feature)
	if err != nil {
		t.Fatal(err)
	}
	if dirty {
		t.Error("isWorktreeDirty = true for a clean worktree")
	}
}
