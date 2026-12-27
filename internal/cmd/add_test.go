package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d-kuro/gwq/internal/git"
)

func TestHandleAddPostCreate(t *testing.T) {
	t.Parallel()

	expAt := time.Now().Add(24 * time.Hour)

	tests := []struct {
		name           string
		inShim         bool
		autoCdOnAdd    bool
		stay           bool
		expiresAt      *time.Time
		wantStdout     string
		wantStderrHas  []string
		wantShellCalls int
	}{
		{
			name:           "shim+stay: path on stdout, msg on stderr",
			inShim:         true,
			stay:           true,
			wantStdout:     "/wt/path\n",
			wantStderrHas:  []string{"Created worktree for branch 'foo'", "path: /wt/path", "from: origin/main (abc1234)"},
			wantShellCalls: 0,
		},
		{
			name:           "shim+auto_cd_on_add: path on stdout",
			inShim:         true,
			autoCdOnAdd:    true,
			wantStdout:     "/wt/path\n",
			wantStderrHas:  []string{"Created worktree for branch 'foo'", "path: /wt/path", "from: origin/main (abc1234)"},
			wantShellCalls: 0,
		},
		{
			name:           "shim+neither: stdout strictly empty",
			inShim:         true,
			wantStdout:     "",
			wantStderrHas:  []string{"Created worktree for branch 'foo'", "path: /wt/path", "from: origin/main (abc1234)"},
			wantShellCalls: 0,
		},
		{
			name:           "shim+stay+expires: two stderr lines, one stdout line",
			inShim:         true,
			stay:           true,
			expiresAt:      &expAt,
			wantStdout:     "/wt/path\n",
			wantStderrHas:  []string{"Created worktree", "Worktree expires at"},
			wantShellCalls: 0,
		},
		{
			name:           "nonshim+stay: launchShell called, msg on stdout",
			stay:           true,
			wantStdout:     "Created worktree for branch 'foo'\n  path: /wt/path\n  from: origin/main (abc1234)\n",
			wantShellCalls: 1,
		},
		{
			name:           "nonshim+no stay: no shell, msg on stdout",
			wantStdout:     "Created worktree for branch 'foo'\n  path: /wt/path\n  from: origin/main (abc1234)\n",
			wantShellCalls: 0,
		},
		{
			name:           "auto_cd_on_add=true but no shim: no effect",
			autoCdOnAdd:    true,
			wantStdout:     "Created worktree for branch 'foo'\n  path: /wt/path\n  from: origin/main (abc1234)\n",
			wantShellCalls: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer
			shellCalls := 0
			fakeLaunch := func(path string) error {
				shellCalls++
				if path != "/wt/path" {
					t.Errorf("launchShell path = %q; want %q", path, "/wt/path")
				}
				return nil
			}

			handleAddPostCreate(
				&stdout, &stderr,
				tt.inShim, tt.autoCdOnAdd,
				addResult{
					Branch:    "foo",
					Path:      "/wt/path",
					Stay:      tt.stay,
					ExpiresAt: tt.expiresAt,
					From:      "origin/main",
					Commit:    "abc1234",
				},
				fakeLaunch,
			)

			if got := stdout.String(); got != tt.wantStdout {
				t.Errorf("stdout = %q; want %q", got, tt.wantStdout)
			}
			for _, sub := range tt.wantStderrHas {
				if !strings.Contains(stderr.String(), sub) {
					t.Errorf("stderr = %q; want to contain %q", stderr.String(), sub)
				}
			}
			if shellCalls != tt.wantShellCalls {
				t.Errorf("launchShell calls = %d; want %d", shellCalls, tt.wantShellCalls)
			}
		})
	}
}

func TestPathShadowsRefWarning(t *testing.T) {
	t.Parallel()

	isCommit := func(ref string) bool { return ref == "origin/ros2" || ref == "main" }

	tests := []struct {
		name       string
		path       string
		pathExists bool
		wantHas    []string
	}{
		{
			name:    "path names a remote branch",
			path:    "origin/ros2",
			wantHas: []string{"'origin/ros2'", "--base origin/ros2", "./origin/ros2"},
		},
		{
			name:    "path names a local branch",
			path:    "main",
			wantHas: []string{"'main'", "--base main"},
		},
		{
			name:       "path already exists on disk",
			path:       "origin/ros2",
			pathExists: true,
		},
		{
			name: "path is not a ref",
			path: "../myapp-feature",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := pathShadowsRefWarning(tt.path, tt.pathExists, isCommit)
			if len(tt.wantHas) == 0 {
				if got != "" {
					t.Errorf("pathShadowsRefWarning() = %q, want empty", got)
				}
				return
			}
			for _, sub := range tt.wantHas {
				if !strings.Contains(got, sub) {
					t.Errorf("pathShadowsRefWarning() = %q, want to contain %q", got, sub)
				}
			}
		})
	}
}

func TestAdd_Base(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantErr  string
		wantHead string // commit of the new worktree
		wantFrom string
	}{
		{name: "without --base", args: []string{"-b", "feature"}, wantHead: "main", wantFrom: "main"},
		{name: "branch", args: []string{"-b", "feature", "--base", "other"}, wantHead: "other", wantFrom: "other"},
		{name: "commit", args: []string{"-b", "feature", "--base", "other~1"}, wantHead: "other~1", wantFrom: "other~1"},
		{name: "unknown ref", args: []string{"-b", "feature", "--base", "missing"}, wantErr: "missing"},
		{name: "empty", args: []string{"-b", "feature", "--base", ""}, wantErr: "--base needs a commit"},
		{name: "without -b", args: []string{"feature", "--base", "other"}, wantErr: "--base requires -b"},
		{name: "with -i", args: []string{"-i", "--base", "other"}, wantErr: "--base cannot be used with -i"},
		{name: "with -i and -b", args: []string{"-i", "-b", "--base", "other"}, wantErr: "--base cannot be used with -i"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := setupRepo(t)
			mustGit(t, repo, "checkout", "-b", "other")
			mustGit(t, repo, "commit", "--allow-empty", "-m", "other 1")
			mustGit(t, repo, "commit", "--allow-empty", "-m", "other 2")
			mustGit(t, repo, "checkout", "main")
			t.Chdir(repo)

			stdout, _, err := executeAdd(t, tt.args...)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("add error = %v, want %q", err, tt.wantErr)
				}
				if _, err := git.New(repo).ShortCommit("refs/heads/feature"); err == nil {
					t.Error("a rejected add left the branch behind")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := shortCommit(t, repo, tt.wantHead)
			if got := shortCommit(t, repo, "refs/heads/feature"); got != want {
				t.Errorf("feature is at %s, want %s (%s)", got, want, tt.wantHead)
			}
			if line := fmt.Sprintf("  from: %s (%s)\n", tt.wantFrom, want); !strings.Contains(stdout, line) {
				t.Errorf("stdout = %q, want to contain %q", stdout, line)
			}
		})
	}
}

func TestAdd_FromIsTheStartCommit(t *testing.T) {
	for _, args := range [][]string{{"-b", "feature"}, {"-b", "feature", "--base", "main"}} {
		t.Run("setup command that commits "+strings.Join(args, " "), func(t *testing.T) {
			repo, _ := setupRepo(t)
			writeConfig(t, fmt.Sprintf("[[repository_settings]]\nrepository = %q\nsetup_commands = [%q]\n",
				repo, "git commit --allow-empty -m setup"))
			t.Chdir(repo)

			stdout, _, err := executeAdd(t, args...)

			if err != nil {
				t.Fatal(err)
			}
			start := shortCommit(t, repo, "main")
			if got := shortCommit(t, repo, "refs/heads/feature~1"); got != start {
				t.Errorf("feature~1 is %s, want %s: the setup command must run once", got, start)
			}
			if want := "from: main (" + start + ")"; !strings.Contains(stdout, want) {
				t.Errorf("stdout = %q, want to contain %q", stdout, want)
			}
		})
	}

	t.Run("tag with the name of the branch", func(t *testing.T) {
		repo, _ := setupRepo(t)
		mustGit(t, repo, "branch", "feature")
		mustGit(t, repo, "commit", "--allow-empty", "-m", "second")
		mustGit(t, repo, "tag", "feature")
		t.Chdir(repo)

		stdout, _, err := executeAdd(t, "feature")

		if err != nil {
			t.Fatal(err)
		}
		if want := "from: feature (" + shortCommit(t, repo, "refs/heads/feature") + ")"; !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want to contain %q", stdout, want)
		}
	})

	t.Run("repository named by GIT_DIR", func(t *testing.T) {
		repo, _ := setupRepo(t)
		mustGit(t, repo, "checkout", "-b", "develop")
		t.Chdir(t.TempDir())
		t.Setenv("GIT_DIR", filepath.Join(repo, ".git"))

		stdout, _, err := executeAdd(t, "-b", "feature")

		if err != nil {
			t.Fatal(err)
		}
		if want := "from: develop ("; !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want to contain %q", stdout, want)
		}
	})
}

func TestAdd_PathShadowsRefWarning(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "new branch", args: []string{"-b", "feature", "other"}, want: true},
		{name: "new branch with --base", args: []string{"-b", "feature", "other", "--base", "main"}},
		{name: "existing branch", args: []string{"existing", "other"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := setupRepo(t)
			mustGit(t, repo, "branch", "other")
			mustGit(t, repo, "branch", "existing")
			t.Chdir(repo)

			_, stderr, err := executeAdd(t, tt.args...)

			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(stderr, "is also a git ref"); got != tt.want {
				t.Errorf("warned = %v, want %v (stderr = %q)", got, tt.want, stderr)
			}
		})
	}
}

func TestAdd_RelativeBaseDir(t *testing.T) {
	const global = "[worktree]\nbasedir = %q\n"
	const perRepository = "[[repository_settings]]\nrepository = \".\"\nbasedir = %q\n"
	tests := []struct {
		name    string
		config  string
		baseDir string
		from    string // relative to the repository
		want    string // relative to the repository
	}{
		{name: "main worktree", config: global, baseDir: "./worktrees", from: ".", want: "worktrees"},
		{name: "subdirectory", config: global, baseDir: "./worktrees", from: "sub", want: "worktrees"},
		{name: "linked worktree", config: global, baseDir: "./worktrees", from: "../trees/linked", want: "worktrees"},
		{name: "parent directory", config: global, baseDir: "../shared", from: "../trees/linked", want: "../shared"},
		{name: "environment variable", config: global, baseDir: "$RELATIVE/worktrees", from: "../trees/linked", want: "relative/worktrees"},
		{name: "repository setting", config: perRepository, baseDir: "./worktrees", from: "../trees/linked", want: "worktrees"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := setupRepo(t)
			t.Setenv("RELATIVE", "relative")
			if err := os.Mkdir(filepath.Join(repo, "sub"), 0755); err != nil {
				t.Fatal(err)
			}
			mustGit(t, repo, "worktree", "add", "-b", "linked", "../trees/linked")
			writeConfig(t, fmt.Sprintf(tt.config, tt.baseDir))
			t.Chdir(filepath.Join(repo, tt.from))

			stdout, _, err := executeAdd(t, "-b", "feature")

			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(repo, tt.want, "github.com", "user", "repo", "feature")
			if line := "  path: " + want + "\n"; !strings.Contains(stdout, line) {
				t.Errorf("stdout = %q, want to contain %q", stdout, line)
			}
		})
	}
}

func TestAdd_BareRepository(t *testing.T) {
	setup := func(t *testing.T, baseDir string) (bare string) {
		t.Helper()
		repo, _ := setupRepo(t)
		bare = filepath.Join(repo, "..", "bare.git")
		linked := filepath.Join(repo, "..", "trees", "linked")
		mustGit(t, repo, "clone", "--bare", repo, bare)
		mustGit(t, bare, "remote", "set-url", "origin", "https://github.com/user/bare.git")
		mustGit(t, bare, "worktree", "add", "-b", "linked", linked)
		writeConfig(t, fmt.Sprintf("[worktree]\nbasedir = %q\n", baseDir))
		t.Chdir(linked)
		return bare
	}

	t.Run("relative basedir starts at the repository", func(t *testing.T) {
		bare := setup(t, "../shared")

		stdout, _, err := executeAdd(t, "-b", "feature")

		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(bare, "..", "shared", "github.com", "user", "bare", "feature")
		if line := "  path: " + want + "\n"; !strings.Contains(stdout, line) {
			t.Errorf("stdout = %q, want to contain %q", stdout, line)
		}
	})

	for _, baseDir := range []string{"./worktrees", "./Worktrees"} {
		t.Run("refuses "+baseDir+", which git prunes", func(t *testing.T) {
			bare := setup(t, baseDir)

			_, _, err := executeAdd(t, "-b", "feature")

			if err == nil || !strings.Contains(err.Error(), "git worktree prune") {
				t.Errorf("add error = %v, want a refusal that names git worktree prune", err)
			}
			if _, err := os.Stat(filepath.Join(bare, baseDir, "github.com")); !os.IsNotExist(err) {
				t.Errorf("a refused add left a directory behind: %v", err)
			}
		})
	}
}

// executeAdd runs `gwq add` with args and returns what it prints.
func executeAdd(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	t.Setenv(envCdShim, "")
	origStdout, origStderr := os.Stdout, os.Stderr
	outFile, errFile := tempFile(t), tempFile(t)
	os.Stdout, os.Stderr = outFile, errFile
	defer func() {
		os.Stdout, os.Stderr = origStdout, origStderr
		for _, name := range []string{"branch", "interactive", "base"} {
			flag := addCmd.Flags().Lookup(name)
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		}
	}()

	err = executeRoot(t, append([]string{"add"}, args...)...)
	return readFile(t, outFile), readFile(t, errFile), err
}

func tempFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func readFile(t *testing.T, f *os.File) string {
	t.Helper()
	content, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func shortCommit(t *testing.T, repo, ref string) string {
	t.Helper()
	commit, err := git.New(repo).ShortCommit(ref)
	if err != nil {
		t.Fatal(err)
	}
	return commit
}
