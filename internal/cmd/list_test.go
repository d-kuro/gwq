package cmd

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/d-kuro/gwq/pkg/models"
)

func TestListGlobalJSON(t *testing.T) {
	repo, feature := setupRepo(t)
	mustGit(t, repo, "worktree", "add", "-b", "feature", feature)
	want := time.Date(2025, 6, 15, 10, 30, 0, 0, time.UTC)
	if err := os.Chtimes(feature, want, want); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)

	stdout, err := executeList(t, "-g", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var worktrees []models.Worktree
	if err := json.Unmarshal([]byte(stdout), &worktrees); err != nil {
		t.Fatalf("list -g --json output %q: %v", stdout, err)
	}
	if len(worktrees) != 1 {
		t.Fatalf("list -g --json returned %d worktrees, want 1", len(worktrees))
	}
	if got := worktrees[0].Branch; got != "feature" {
		t.Errorf("branch = %q, want feature", got)
	}
	if got := worktrees[0].CreatedAt; !got.Equal(want) {
		t.Errorf("created_at = %v, want %v", got, want)
	}
}

// executeList runs `gwq list` with args and returns what it prints.
func executeList(t *testing.T, args ...string) (stdout string, err error) {
	t.Helper()
	origStdout := os.Stdout
	outFile := tempFile(t)
	os.Stdout = outFile
	defer func() {
		os.Stdout = origStdout
		listVerbose, listJSON, listGlobal = false, false, false
	}()

	err = executeRoot(t, append([]string{"list"}, args...)...)
	return readFile(t, outFile), err
}
