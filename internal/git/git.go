// Package git provides Git operations for the gwq application.
package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Git provides Git command operations.
type Git struct {
	workDir       string
	gitDir        string // passed as --git-dir when set
	inheritedRepo bool   // obey GIT_DIR and the other repository variables
}

// New creates a new Git instance for the repository that contains workDir.
func New(workDir string) *Git {
	return &Git{
		workDir: workDir,
	}
}

// NewFromCwd creates a new Git instance for the repository that git itself
// would use here: the one GIT_DIR names, or else the one that contains the
// current working directory.
func NewFromCwd() (*Git, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get current directory: %w", err)
	}
	return &Git{workDir: cwd, inheritedRepo: true}, nil
}

// RunCommand executes a git command with the provided arguments and returns the output.
// The command is executed in the Git instance's working directory if set.
func (g *Git) RunCommand(args ...string) (string, error) {
	return g.run(args...)
}

// RunWithContext executes a git command with context support for cancellation and timeout.
func (g *Git) RunWithContext(ctx context.Context, args ...string) (string, error) {
	return g.runWithContext(ctx, args...)
}

// run executes a git command.
func (g *Git) run(args ...string) (string, error) {
	return g.runWithContext(context.Background(), args...)
}

// runWithContext executes a git command with context support.
func (g *Git) runWithContext(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if g.gitDir != "" {
		cmd.Args = append([]string{"git", "--git-dir=" + g.gitDir}, args...)
	}
	cmd.Dir = g.workDir
	if !g.inheritedRepo {
		DropInheritedRepo(cmd)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), ctx.Err())
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), stderr.String())
	}

	return stdout.String(), nil
}
