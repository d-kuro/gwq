package cmd

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/d-kuro/gwq/internal/git"
	"github.com/d-kuro/gwq/internal/registry"
	"github.com/spf13/viper"
)

func TestRemove_DeleteBranch(t *testing.T) {
	const (
		fromRepo     = "repo"
		fromWorktree = "worktrees/feature"
		fromLink     = "link" // symlink to a subdirectory of the repository
		fromOutside  = "."
	)

	tests := []struct {
		name       string
		args       []string
		from       string
		sameTag    bool
		unmerged   bool
		wantErr    bool
		wantBranch bool
	}{
		{name: "local", args: []string{"-b"}, from: fromRepo},
		{name: "local inside the worktree", args: []string{"-b"}, from: fromWorktree},
		{name: "local through a symlink", args: []string{"-b"}, from: fromLink},
		{name: "local unmerged", args: []string{"-b"}, from: fromRepo, unmerged: true, wantErr: true, wantBranch: true},
		{name: "global", args: []string{"-g", "-b"}, from: fromOutside},
		{name: "global inside the worktree", args: []string{"-g", "-b"}, from: fromWorktree},
		{name: "global with a tag of the same name", args: []string{"-g", "-b"}, from: fromOutside, sameTag: true},
		{name: "global unmerged", args: []string{"-g", "-b"}, from: fromOutside, unmerged: true, wantErr: true, wantBranch: true},
		{name: "global unmerged forced", args: []string{"-g", "-b", "--force-delete-branch"}, from: fromOutside, unmerged: true},
		{name: "global without -b", args: []string{"-g"}, from: fromOutside, wantBranch: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, worktreePath := setupRemoveRepo(t)
			home := filepath.Dir(repo)
			subDir := filepath.Join(repo, "sub")
			if err := os.Mkdir(subDir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(subDir, filepath.Join(home, fromLink)); err != nil {
				t.Fatal(err)
			}
			mustGit(t, repo, "worktree", "add", "-b", "feature", worktreePath)
			if tt.sameTag {
				mustGit(t, repo, "tag", "feature")
			}
			if tt.unmerged {
				mustGit(t, worktreePath, "commit", "--allow-empty", "-m", "unmerged")
			}
			registerWorktree(t, worktreePath)
			t.Chdir(filepath.Join(home, tt.from))

			err := executeRemove(t, append(tt.args, "feature")...)

			if (err != nil) != tt.wantErr {
				t.Errorf("remove error = %v, wantErr %v", err, tt.wantErr)
			}
			if _, err := os.Stat(worktreePath); !os.IsNotExist(err) {
				t.Errorf("worktree still exists (stat error = %v)", err)
			}
			if _, ok := openRegistry(t).Get(worktreePath); ok {
				t.Error("registry still lists the removed worktree")
			}
			_, err = git.New(repo).RunCommand("show-ref", "--verify", "refs/heads/feature")
			if gotBranch := err == nil; gotBranch != tt.wantBranch {
				t.Errorf("branch exists = %v, want %v", gotBranch, tt.wantBranch)
			}
		})
	}
}

func TestRemove_DeleteBranchDetachedHead(t *testing.T) {
	for _, args := range [][]string{{"-b", "feature"}, {"-g", "-b", "feature"}} {
		repo, worktreePath := setupRemoveRepo(t)
		mustGit(t, repo, "worktree", "add", "--detach", worktreePath)
		t.Chdir(repo)

		if err := executeRemove(t, args...); err != nil {
			t.Errorf("remove %v error = %v, want nil: a detached worktree has no branch to delete", args, err)
		}
		if _, err := os.Stat(worktreePath); !os.IsNotExist(err) {
			t.Errorf("remove %v left the worktree (stat error = %v)", args, err)
		}
	}
}

func TestRemove_ReportsFailedRemoval(t *testing.T) {
	for _, args := range [][]string{{"feature"}, {"-g", "feature"}} {
		repo, worktreePath := setupRemoveRepo(t)
		mustGit(t, repo, "worktree", "add", "-b", "feature", worktreePath)
		if err := os.WriteFile(filepath.Join(worktreePath, "untracked"), nil, 0644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(repo)

		if err := executeRemove(t, args...); err == nil {
			t.Errorf("remove %v error = nil, want an error for a dirty worktree", args)
		}
		if _, err := os.Stat(worktreePath); err != nil {
			t.Errorf("remove %v deleted a dirty worktree: %v", args, err)
		}
	}
}

// setupRemoveRepo creates a repository and returns it with a free worktree
// path inside the default basedir.
func setupRemoveRepo(t *testing.T) (repo, worktreePath string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir()) // git reports resolved paths
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Test User")
		t.Setenv("GIT_"+role+"_EMAIL", "test@example.com")
	}

	repo = filepath.Join(home, "repo")
	mustGit(t, home, "init", "-b", "main", repo)
	mustGit(t, repo, "commit", "--allow-empty", "-m", "initial")
	mustGit(t, repo, "remote", "add", "origin", "https://github.com/user/repo.git")
	return repo, filepath.Join(home, "worktrees", "feature")
}

func openRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func registerWorktree(t *testing.T, path string) {
	t.Helper()
	if err := openRegistry(t).Register(&registry.WorktreeEntry{Path: path}); err != nil {
		t.Fatal(err)
	}
}

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git.New(dir).RunCommand(args...); err != nil {
		t.Fatal(err)
	}
}

// executeRemove runs `gwq remove` with args through the root command.
func executeRemove(t *testing.T, args ...string) error {
	t.Helper()
	defer func() { removeGlobal, deleteBranch, forceDeleteBranch = false, false, false }()
	return executeRoot(t, append([]string{"remove"}, args...)...)
}

func executeRoot(t *testing.T, args ...string) error {
	t.Helper()
	viper.Reset()
	rootCmd.SetOut(io.Discard)
	rootCmd.SetErr(io.Discard)
	rootCmd.SetArgs(args)
	defer func() {
		viper.Reset()
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	}()
	return rootCmd.Execute()
}
