package git

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/d-kuro/gwq/pkg/models"
)

// GetRepositoryName returns the name of the repository.
func (g *Git) GetRepositoryName() (string, error) {
	rootDir, err := g.getRootDir()
	if err != nil {
		return "", err
	}
	return filepath.Base(rootDir), nil
}

// GetMainRepositoryPath returns the root path of the main repository.
// It returns the main repo root even when called from inside a worktree.
func (g *Git) GetMainRepositoryPath() (string, error) {
	return g.getMainRepoRoot()
}

// MainRepository returns a Git bound to the git directory that all worktrees
// share, so it keeps working after the worktree g runs in is removed.
func (g *Git) MainRepository() (*Git, error) {
	commonDir, err := g.getCommonDir()
	if err != nil {
		return nil, err
	}
	// safe.bareRepository=explicit rejects a bare repository found from the
	// working directory, so name the git directory as well.
	return &Git{workDir: commonDir, gitDir: commonDir}, nil
}

// GetRepositoryURL returns the remote origin URL of the repository.
func (g *Git) GetRepositoryURL() (string, error) {
	output, err := g.run("remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("failed to get repository URL: %w", err)
	}
	return strings.TrimSpace(output), nil
}

// GetRecentCommits returns recent commits for a specific path.
func (g *Git) GetRecentCommits(path string, limit int) ([]models.CommitInfo, error) {
	args := []string{"log", fmt.Sprintf("-%d", limit), "--pretty=format:%H|%s|%an|%ai"}
	output, err := New(path).run(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get recent commits: %w", err)
	}

	var commits []models.CommitInfo
	lines := strings.SplitSeq(strings.TrimSpace(output), "\n")

	for line := range lines {
		if line == "" {
			continue
		}

		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}

		date, _ := time.Parse("2006-01-02 15:04:05 -0700", parts[3])

		commits = append(commits, models.CommitInfo{
			Hash:    parts[0],
			Message: parts[1],
			Author:  parts[2],
			Date:    date,
		})
	}

	return commits, nil
}

// getCommonDir returns the absolute path of the git directory that all
// worktrees of the repository share.
func (g *Git) getCommonDir() (string, error) {
	output, err := g.run("rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("failed to get git common dir: %w", err)
	}
	commonDir := strings.TrimSpace(output)

	if !filepath.IsAbs(commonDir) {
		// git resolves symlinks before it prints a path like "../.git".
		workDir, err := filepath.EvalSymlinks(g.workDir)
		if err != nil {
			return "", fmt.Errorf("failed to resolve working directory: %w", err)
		}
		commonDir = filepath.Join(workDir, commonDir)
	}

	return filepath.Clean(commonDir), nil
}

// getMainRepoRoot returns the main repository root directory using git-common-dir.
// This works correctly from both the main repo and worktrees.
func (g *Git) getMainRepoRoot() (string, error) {
	repo, err := g.MainRepository()
	if err != nil {
		return "", err
	}
	commonDir := repo.gitDir

	// The root is the parent of the common directory when the parent's .git
	// entry leads to it: a normal repository, a bare repository cloned into
	// <root>/.git, or the ".bare" layout (<root>/.git containing
	// "gitdir: ./.bare"). A submodule records its root in core.worktree
	// instead. Otherwise the common directory is a standalone bare repository
	// and is the root itself; taking its parent would collapse every bare
	// repository under the same directory.
	repoRoot := filepath.Dir(commonDir)
	if !gitEntryLeadsTo(repoRoot, commonDir) {
		if repoRoot, err = repo.getRootDir(); err != nil {
			repoRoot = commonDir
		}
	}

	// Resolve symlinks to ensure consistent path comparison
	// (e.g., macOS /var -> /private/var)
	if resolved, err := filepath.EvalSymlinks(repoRoot); err == nil {
		repoRoot = resolved
	}

	return repoRoot, nil
}

// gitEntryLeadsTo checks whether dir/.git is gitDir itself or a "gitdir:"
// file pointing at it.
func gitEntryLeadsTo(dir, gitDir string) bool {
	entry := filepath.Join(dir, ".git")
	if content, err := os.ReadFile(entry); err == nil {
		target, ok := strings.CutPrefix(strings.TrimSpace(string(content)), "gitdir: ")
		if !ok {
			return false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		entry = target
	}
	entryInfo, err := os.Stat(entry)
	if err != nil {
		return false
	}
	gitDirInfo, err := os.Stat(gitDir)
	if err != nil {
		return false
	}
	return os.SameFile(entryInfo, gitDirInfo)
}

// getRootDir returns the repository root directory.
func (g *Git) getRootDir() (string, error) {
	output, err := g.run("rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("failed to get repository root: %w", err)
	}
	return strings.TrimSpace(output), nil
}
