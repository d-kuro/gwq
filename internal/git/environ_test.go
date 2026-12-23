package git

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestInheritedRepository(t *testing.T) {
	caller := NewTestRepository(t)
	target := NewTestRepository(t)
	target.CreateBranch(t, "target")
	t.Chdir(target.Path)

	callerGitDir := filepath.Join(caller.Path, ".git")
	for name, value := range map[string]string{
		"GIT_DIR":              callerGitDir,
		"GIT_COMMON_DIR":       callerGitDir,
		"GIT_WORK_TREE":        caller.Path,
		"GIT_INDEX_FILE":       filepath.Join(callerGitDir, "missing-index"),
		"GIT_OBJECT_DIRECTORY": filepath.Join(callerGitDir, "objects"),
		"GIT_PREFIX":           "sub/",
	} {
		t.Setenv(name, value)
	}

	t.Run("New uses the repository at the path", func(t *testing.T) {
		got, err := New(target.Path).RunCommand("status", "--porcelain", "--branch")
		if err != nil {
			t.Fatal(err)
		}
		if want := "## target\n"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
	})

	t.Run("NewFromCwd uses the repository the caller named", func(t *testing.T) {
		g, err := NewFromCwd()
		if err != nil {
			t.Fatal(err)
		}
		got, err := g.RunCommand("symbolic-ref", "--short", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		if branch := strings.TrimSpace(got); branch != "main" {
			t.Errorf("branch = %q, want main", branch)
		}
	})
}

func TestNew_KeepsInheritedConfig(t *testing.T) {
	repo := NewTestRepository(t)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'gwq.parameters=kept'")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "gwq.count")
	t.Setenv("GIT_CONFIG_VALUE_0", "kept")

	for _, key := range []string{"gwq.parameters", "gwq.count"} {
		if _, err := New(repo.Path).RunCommand("config", "--get", key); err != nil {
			t.Errorf("config %s is lost: %v", key, err)
		}
	}
}

// With safe.bareRepository=explicit, git opens a bare repository only when
// GIT_DIR or --git-dir names it.
func TestListWorktrees_ExplicitBareRepository(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "repo.git")
	newBareRepository(t, NewTestRepository(t), bare)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "safe.bareRepository")
	t.Setenv("GIT_CONFIG_VALUE_0", "explicit")
	t.Setenv("GIT_DIR", bare)
	t.Chdir(t.TempDir())

	g, err := NewFromCwd()
	if err != nil {
		t.Fatal(err)
	}
	worktrees, err := g.ListWorktrees()
	if err != nil {
		t.Fatal(err)
	}
	if len(worktrees) != 1 || worktrees[0].Branch != "main" {
		t.Errorf("worktrees = %+v, want the bare repository on main", worktrees)
	}
}
