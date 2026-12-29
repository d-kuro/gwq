package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/d-kuro/gwq/internal/git"
	"github.com/d-kuro/gwq/internal/registry"
	"github.com/d-kuro/gwq/internal/ui"
	"github.com/d-kuro/gwq/pkg/models"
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
			repo, worktreePath := setupRepo(t)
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
		repo, worktreePath := setupRepo(t)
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
		repo, worktreePath := setupRepo(t)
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

func TestRemoval_KeepsNestedWorktree(t *testing.T) {
	tests := []struct {
		args        []string
		wantRefusal bool // prune reports a skipped worktree without an error
	}{
		{args: []string{"remove", "feature/outer"}, wantRefusal: true},
		{args: []string{"remove", "-f", "feature/outer"}, wantRefusal: true},
		{args: []string{"remove", "-g", "feature/outer"}, wantRefusal: true},
		{args: []string{"prune", "--expired"}},
		{args: []string{"prune", "--expired", "--force"}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			repo, outer, inner := setupNestedWorktrees(t)
			unsaved := filepath.Join(inner, "unsaved")
			if err := os.WriteFile(unsaved, nil, 0644); err != nil {
				t.Fatal(err)
			}
			expired := time.Now().Add(-time.Hour)
			if err := openRegistry(t).Register(&registry.WorktreeEntry{Path: outer, ExpiresAt: &expired}); err != nil {
				t.Fatal(err)
			}
			t.Chdir(repo)
			t.Cleanup(func() { removeForce, removeGlobal, pruneExpired, pruneForce = false, false, false, false })

			err := executeRoot(t, tt.args...)

			if tt.wantRefusal && (err == nil || !strings.Contains(err.Error(), "contains the worktree")) {
				t.Errorf("error = %v, want it to name the inner worktree", err)
			}
			if !tt.wantRefusal && err != nil {
				t.Error(err)
			}

			if _, err := os.Stat(unsaved); err != nil {
				t.Errorf("unsaved work in the inner worktree is gone: %v", err)
			}
		})
	}
}

func TestPruneExpiredDryRun_NestedWorktree(t *testing.T) {
	repo, outer, inner := setupNestedWorktrees(t)
	expired := time.Now().Add(-time.Hour)
	if err := openRegistry(t).Register(&registry.WorktreeEntry{Path: outer, ExpiresAt: &expired}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	origStdout, outFile := os.Stdout, tempFile(t)
	os.Stdout = outFile
	t.Cleanup(func() {
		os.Stdout = origStdout
		pruneExpired, pruneDryRun = false, false
	})

	if err := executeRoot(t, "prune", "--expired", "--dry-run"); err != nil {
		t.Fatal(err)
	}

	want := "Would skip (contains the worktree " + inner
	if got := readFile(t, outFile); !strings.Contains(got, want) {
		t.Errorf("output = %q, want it to contain %q", got, want)
	}
}

func TestRemoveTargets_NestedWorktreeFirst(t *testing.T) {
	repo, outer, inner := setupNestedWorktrees(t)
	ctx := &CommandContext{Printer: ui.New(&models.UIConfig{})}

	err := removeTargets(ctx, []removeTarget{
		{repo: git.New(repo), path: outer, label: "outer"},
		{repo: git.New(repo), path: inner, label: "inner"},
	})

	if err != nil {
		t.Errorf("removeTargets() error = %v", err)
	}
	if _, err := os.Stat(outer); !os.IsNotExist(err) {
		t.Errorf("outer worktree still exists (stat error = %v)", err)
	}
}

// setupNestedWorktrees creates a repository with a worktree inside another one,
// at a path that git ignores, as basedir = "./worktrees" does.
func setupNestedWorktrees(t *testing.T) (repo, outer, inner string) {
	t.Helper()
	repo, outer = setupRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("worktrees/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, repo, "add", ".gitignore")
	mustGit(t, repo, "commit", "-m", "ignore worktrees")
	inner = filepath.Join(outer, "worktrees", "inner")
	mustGit(t, repo, "worktree", "add", "-b", "feature/outer", outer)
	mustGit(t, repo, "worktree", "add", "-b", "feature/inner", inner)
	return repo, outer, inner
}

// setupRepo creates a repository and returns it with a free worktree
// path inside the default basedir.
func setupRepo(t *testing.T) (repo, worktreePath string) {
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

func TestRemove_MultiplePatterns(t *testing.T) {
	for _, global := range []bool{false, true} {
		mode := "local"
		if global {
			mode = "global"
		}
		for _, tt := range []struct {
			name        string
			patterns    []string
			flags       []string
			dirty       bool
			wantErr     bool
			wantRemoved []string
		}{
			{name: "unique", patterns: []string{"feature/alpha", "bugfix/beta"}, wantRemoved: []string{"alpha", "beta"}},
			{name: "overlap", patterns: []string{"feature/alpha", "alpha", "bugfix/beta", "bugfix/beta"}, wantRemoved: []string{"alpha", "beta"}},
			{name: "unknown aborts", patterns: []string{"feature/alpha", "not-found"}, wantErr: true},
			{name: "empty aborts", patterns: []string{"feature/alpha", ""}, wantErr: true},
			{name: "protected working tree", patterns: []string{"feature/alpha", "main"}, wantErr: true},
			{name: "dirty retained", patterns: []string{"feature/alpha", "bugfix/beta"}, dirty: true, wantErr: true, wantRemoved: []string{"alpha"}},
			{name: "force", patterns: []string{"feature/alpha", "bugfix/beta"}, flags: []string{"-f"}, dirty: true, wantRemoved: []string{"alpha", "beta"}},
			{name: "delete branches", patterns: []string{"feature/alpha", "bugfix/beta"}, flags: []string{"-b"}, wantRemoved: []string{"alpha", "beta"}},
			{name: "dry run deduplicates", patterns: []string{"feature/alpha", "alpha", "bugfix/beta"}, flags: []string{"--dry-run", "-b"}},
		} {
			t.Run(mode+"/"+tt.name, func(t *testing.T) {
				repo, freePath := setupRepo(t)
				paths := map[string]string{}
				branches := map[string]string{"alpha": "feature/alpha", "beta": "bugfix/beta", "keep": "feature/keep"}
				for name, branch := range branches {
					path := filepath.Join(filepath.Dir(freePath), name)
					paths[name] = path
					mustGit(t, repo, "worktree", "add", "-b", branch, path)
					registerWorktree(t, path)
				}
				if tt.dirty {
					if err := os.WriteFile(filepath.Join(paths["beta"], "unsaved"), []byte("keep me"), 0644); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(repo)
				if global {
					t.Chdir(filepath.Dir(repo))
				}
				t.Cleanup(func() { removeForce, removeDryRun = false, false })
				origStdout, outFile := os.Stdout, tempFile(t)
				os.Stdout = outFile
				t.Cleanup(func() { os.Stdout = origStdout })
				args := append([]string{}, tt.flags...)
				if global {
					args = append(args, "-g")
				}
				args = append(args, tt.patterns...)
				err := executeRemove(t, args...)
				if (err != nil) != tt.wantErr {
					t.Errorf("remove error = %v, wantErr %v", err, tt.wantErr)
				}
				for name, path := range paths {
					wantRemoved := slices.Contains(tt.wantRemoved, name)
					if _, err := os.Stat(path); os.IsNotExist(err) != wantRemoved {
						t.Errorf("worktree %s stat error = %v, want removed %v", name, err, wantRemoved)
					}
					if _, registered := openRegistry(t).Get(path); registered == wantRemoved {
						t.Errorf("worktree %s registered = %v, want removed %v", name, registered, wantRemoved)
					}
					_, err := git.New(repo).RunCommand("show-ref", "--verify", "refs/heads/"+branches[name])
					wantBranch := !wantRemoved || !slices.Contains(tt.flags, "-b")
					if (err == nil) != wantBranch {
						t.Errorf("branch %s exists = %v, want %v", branches[name], err == nil, wantBranch)
					}
				}
				if slices.Contains(tt.flags, "--dry-run") {
					out := readFile(t, outFile)
					for _, name := range []string{"alpha", "beta"} {
						if strings.Count(out, paths[name]) != 1 || strings.Count(out, "Would delete branch: "+branches[name]) != 1 {
							t.Errorf("dry-run output does not list %s and its branch exactly once: %q", name, out)
						}
					}
					if strings.Contains(out, paths["keep"]) {
						t.Errorf("dry-run wrongly selects unrelated worktree: %q", out)
					}
				}
			})
		}
	}
}

func TestResolveRemovePatterns(t *testing.T) {
	all := []string{"alpha", "beta", "beta-extra"}
	match := func(pattern string) ([]string, error) {
		var matches []string
		for _, item := range all {
			if strings.Contains(item, pattern) {
				matches = append(matches, item)
			}
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("no match: %s", pattern)
		}
		return matches, nil
	}
	for _, tt := range []struct {
		name       string
		patterns   []string
		want       []string
		pick       []string
		candidates []string
		cancel     bool
		wantErr    string
	}{
		{name: "exact patterns bypass finder", patterns: []string{"alpha", "beta-extra"}, want: []string{"alpha", "beta-extra"}},
		{name: "ambiguous pattern uses finder", patterns: []string{"alpha", "beta"}, want: []string{"alpha", "beta-extra"}, pick: []string{"beta-extra"}, candidates: []string{"beta", "beta-extra"}},
		{name: "no patterns retains finder", want: []string{"beta"}, pick: []string{"beta"}, candidates: all},
		{name: "cancellation aborts selection", patterns: []string{"alpha", "beta"}, cancel: true, candidates: []string{"beta", "beta-extra"}, wantErr: "cancelled"},
		{name: "missing later pattern aborts selection", patterns: []string{"alpha", "missing"}, wantErr: "missing"},
		{name: "empty later pattern aborts selection", patterns: []string{"alpha", ""}, wantErr: "empty"},
		{name: "empty finder result aborts selection", patterns: []string{"alpha", "beta"}, candidates: []string{"beta", "beta-extra"}, wantErr: "cancelled"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			got, err := resolveRemovePatterns(tt.patterns, all, match, func(candidates []string) ([]string, error) {
				calls++
				if !slices.Equal(candidates, tt.candidates) {
					t.Errorf("finder candidates = %v, want %v", candidates, tt.candidates)
				}
				if tt.cancel {
					return nil, fmt.Errorf("user cancelled")
				}
				return tt.pick, nil
			})
			if (tt.wantErr == "" && err != nil) || (tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr))) {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("selected = %v, want %v", got, tt.want)
			}
			wantCalls := 0
			if tt.candidates != nil {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Errorf("finder called %d times, want %d", calls, wantCalls)
			}
		})
	}
}

func TestRemove_MultiplePatternsNestedWorktreeFirst(t *testing.T) {
	repo, outer, inner := setupNestedWorktrees(t)
	t.Chdir(repo)
	if err := executeRemove(t, "feature/outer", "feature/inner"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{inner, outer} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("worktree still exists: %s (stat error = %v)", path, err)
		}
	}
}

func TestRemove_CompletesAdditionalPatterns(t *testing.T) {
	repo, worktreePath := setupRepo(t)
	mustGit(t, repo, "worktree", "add", "-b", "feature", worktreePath)
	if err := openRegistry(t).Register(&registry.WorktreeEntry{
		Repository: "repo", Branch: "feature", Path: worktreePath,
	}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	t.Cleanup(func() { removeGlobal = false })
	for _, global := range []bool{false, true} {
		removeGlobal = global
		got, _ := removeCmd.ValidArgsFunction(removeCmd, []string{"some-other-worktree"}, "fea")
		wantPrefix := "feature\t"
		if global {
			wantPrefix = "repo:feature\t"
		}
		if len(got) != 1 || !strings.HasPrefix(got[0], wantPrefix) {
			t.Errorf("global=%v completion = %v, want one result with prefix %q", global, got, wantPrefix)
		}
	}
}
