package git

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/d-kuro/gwq/pkg/models"
)

// ListWorktrees returns a list of all worktrees in the repository.
func (g *Git) ListWorktrees() ([]models.Worktree, error) {
	output, err := g.run("worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("failed to list worktrees: %w", err)
	}

	var worktrees []models.Worktree
	lines := strings.Split(strings.TrimSpace(output), "\n")

	for i := 0; i < len(lines); i++ {
		if after, ok := strings.CutPrefix(lines[i], "worktree "); ok {
			path := after

			var branch, commitHash string

			for j := i + 1; j < len(lines) && !strings.HasPrefix(lines[j], "worktree "); j++ {
				if after, ok := strings.CutPrefix(lines[j], "branch "); ok {
					branch = after
					// Remove refs/heads/ prefix if present
					branch = strings.TrimPrefix(branch, "refs/heads/")
				} else if after, ok := strings.CutPrefix(lines[j], "HEAD "); ok {
					commitHash = after
				} else if lines[j] == "bare" {
					// git may refuse to open a bare repository by its path
					// alone (safe.bareRepository=explicit).
					if repo, err := g.MainRepository(); err == nil {
						branch = repo.CurrentBranch()
					}
				}
				i = j
			}

			if branch == "" {
				branch = New(path).CurrentBranch()
			}

			info, err := os.Stat(path)
			var createdAt time.Time
			if err == nil {
				createdAt = info.ModTime()
			}

			worktrees = append(worktrees, models.Worktree{
				Path:       path,
				Branch:     branch,
				CommitHash: commitHash,
				CreatedAt:  createdAt,
			})
		}
	}

	// git lists the main worktree, or the bare repository, first.
	if len(worktrees) > 0 {
		worktrees[0].IsMain = true
	}

	return worktrees, nil
}

// CheckWorktreePath returns an error when path lies in the directory where git
// keeps its own records of worktrees. `git worktree prune`, which `git gc` also
// runs, deletes everything else in there.
func (g *Git) CheckWorktreePath(path string) error {
	commonDir, err := g.getCommonDir()
	if err != nil {
		return err
	}
	gitDir, err := os.Stat(commonDir)
	if err != nil {
		return err
	}
	for dir := path; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if !strings.EqualFold(filepath.Base(dir), "worktrees") { // macOS and Windows ignore case
			continue
		}
		if parent, err := os.Stat(filepath.Dir(dir)); err == nil && os.SameFile(parent, gitDir) {
			return fmt.Errorf("%s is inside %s, where `git worktree prune` would delete it: use another path or basedir", path, dir)
		}
	}
	return nil
}

// AddWorktree creates a new worktree.
func (g *Git) AddWorktree(path, branch string, createBranch bool) error {
	args := []string{"worktree", "add"}

	if createBranch {
		args = append(args, "-b", branch, path)
	} else {
		args = append(args, path, branch)
	}

	if _, err := g.run(args...); err != nil {
		return fmt.Errorf("failed to add worktree: %w", err)
	}

	return nil
}

// AddWorktreeFromBase creates a new worktree with a branch from a specific base branch.
func (g *Git) AddWorktreeFromBase(path, branch, baseBranch string) error {
	args := []string{"worktree", "add", "-b", branch, path}

	if baseBranch != "" {
		args = append(args, baseBranch)
	}

	if _, err := g.run(args...); err != nil {
		return fmt.Errorf("failed to add worktree from base branch %s: %w", baseBranch, err)
	}

	return nil
}

// RemoveWorktree removes a worktree. It refuses, even with force, when another
// worktree lies inside: git would delete it with its uncommitted changes, and
// does not count it as a change when its path is ignored.
func (g *Git) RemoveWorktree(path string, force bool) error {
	if err := g.CheckNestedWorktree(path); err != nil {
		return err
	}

	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, path)

	if _, err := g.run(args...); err != nil {
		return fmt.Errorf("failed to remove worktree: %w", err)
	}

	return nil
}

// CheckNestedWorktree returns an error when another worktree of the repository
// lies inside the worktree at path.
func (g *Git) CheckNestedWorktree(path string) error {
	root, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	worktrees, err := g.ListWorktrees()
	if err != nil {
		return err
	}
	for _, wt := range worktrees {
		dir, err := filepath.EvalSymlinks(wt.Path)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue // deleted without git
		}
		if err != nil {
			return err
		}
		for dir != filepath.Dir(dir) {
			dir = filepath.Dir(dir)
			info, err := os.Stat(dir)
			if err != nil {
				return err
			}
			if os.SameFile(info, root) {
				return fmt.Errorf("contains the worktree %s: remove that one first", wt.Path)
			}
		}
	}
	return nil
}

// PruneWorktrees removes worktree information for deleted directories.
func (g *Git) PruneWorktrees() error {
	if _, err := g.run("worktree", "prune"); err != nil {
		return fmt.Errorf("failed to prune worktrees: %w", err)
	}
	return nil
}
