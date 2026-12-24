package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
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

func TestWorktreeHeadCommit(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("commit", "-q", "--allow-empty", "-m", "c1")
	want := run("rev-parse", "--short", "HEAD")
	run("commit", "-q", "--allow-empty", "-m", "c2")
	// A tag with the same name as the checked-out branch, pointing elsewhere.
	// Resolving the branch name would pick the tag; the worktree HEAD must win.
	run("tag", "feat")
	run("checkout", "-q", "-b", "feat", "HEAD~1")

	if got := worktreeHeadCommit(dir); got != want {
		t.Errorf("worktreeHeadCommit() = %q, want %q (worktree HEAD)", got, want)
	}
}
