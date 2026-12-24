package tmux

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A new tmux server keeps the environment of the command that starts it, and
// passes it to every later session.
func TestNewSession_InheritedGitDir(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	fakeTmux := filepath.Join(dir, "tmux")
	t.Setenv("OUT", out)
	script := "#!/bin/sh\necho \"${GIT_DIR-unset}\" > \"$OUT\"\n"
	if err := os.WriteFile(fakeTmux, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", "/caller/.git")

	err := NewTmuxCommand(fakeTmux).NewSessionWithCommandContext(context.Background(), "s", dir, "true")
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := "unset\n"; string(got) != want {
		t.Errorf("GIT_DIR = %q, want %q", got, want)
	}
}
