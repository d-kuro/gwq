package cmd

import (
	"errors"
	"fmt"
	"slices"

	"github.com/d-kuro/gwq/internal/discovery"
	"github.com/d-kuro/gwq/internal/git"
	"github.com/d-kuro/gwq/internal/registry"
	"github.com/d-kuro/gwq/pkg/models"
	"github.com/spf13/cobra"
)

var (
	removeForce       bool
	removeDryRun      bool
	removeGlobal      bool
	deleteBranch      bool
	forceDeleteBranch bool
)

// removeCmd represents the remove command.
var removeCmd = &cobra.Command{
	Use:     "remove [patterns...]",
	Aliases: []string{"rm"},
	Short:   "Delete worktrees",
	Long: `Delete worktrees from the repository.

If no pattern is provided, shows a fuzzy finder to select worktrees.
Each non-empty pattern can match against branch name or path. All patterns must match
a removable worktree before removal starts; ambiguous patterns use the fuzzy
finder to select targets. Worktrees matched more than once are removed only once.

By default, only the worktree directory is removed and the branch is preserved.
Use -b flag to also delete the branch after removing the worktree.

A worktree that contains another worktree of the same repository is not
removed, even with -f. Remove the inner one first.

When run inside a git repository, shows worktrees for the current repository.
When run outside a git repository, shows all worktrees from the configured base directory.
Use -g flag to always show all worktrees from the base directory.`,
	Example: `  # Select and delete using fuzzy finder
  gwq remove

  # Delete by pattern matching
  gwq remove feature/old

  # Delete multiple worktrees
  gwq remove feature/old bugfix/done

  # Force delete even if dirty
  gwq remove -f feature/broken

  # Delete worktree and branch
  gwq remove -b feature/completed

  # Force delete branch even if not merged
  gwq remove -b --force-delete-branch feature/abandoned

  # Show what would be deleted
  gwq remove --dry-run feature/old

  # Remove from all worktrees in base directory
  gwq remove -g myapp:feature/old`,
	RunE: runRemove,
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if removeGlobal {
			return getGlobalWorktreeCompletions(cmd, nil, toComplete)
		}
		return getRemoveCompletions(cmd, args, toComplete)
	},
}

func init() {
	rootCmd.AddCommand(removeCmd)

	removeCmd.Flags().BoolVarP(&removeForce, "force", "f", false, "Force delete even if dirty")
	removeCmd.Flags().BoolVarP(&removeDryRun, "dry-run", "d", false, "Show deletion targets only")
	removeCmd.Flags().BoolVarP(&removeGlobal, "global", "g", false, "Remove from any worktree in the configured base directory")
	removeCmd.Flags().BoolVarP(&deleteBranch, "delete-branch", "b", false, "Also delete the branch after removing worktree")
	removeCmd.Flags().BoolVar(&forceDeleteBranch, "force-delete-branch", false, "Force delete the branch even if not merged")
}

func runRemove(cmd *cobra.Command, args []string) error {
	return ExecuteWithArgs(false, func(ctx *CommandContext, cmd *cobra.Command, args []string) error {
		// The usage text would push failed removals off the screen.
		cmd.SilenceUsage = true

		// Try to get git context, but don't fail if we're not in a git repo
		gitCtx, gitErr := NewGitCommandContext()
		if gitErr == nil {
			ctx = gitCtx
		}

		return ctx.WithGlobalLocalSupport(
			removeGlobal,
			func(ctx *CommandContext) error {
				return removeLocalWorktree(ctx, args)
			},
			func(ctx *CommandContext) error {
				return removeGlobalWorktree(ctx, args)
			},
		)
	})(cmd, args)
}

func removeLocalWorktree(ctx *CommandContext, args []string) error {
	worktrees, err := ctx.WorktreeManager.List()
	if err != nil {
		return fmt.Errorf("failed to list worktrees: %w", err)
	}

	nonMainWorktrees := filterNonMainWorktrees(worktrees)
	if len(nonMainWorktrees) == 0 {
		return fmt.Errorf("no removable worktrees found")
	}

	toRemove, err := resolveRemovePatterns(args, nonMainWorktrees, func(pattern string) ([]models.Worktree, error) {
		matches, err := ctx.WorktreeManager.GetMatchingWorktrees(pattern)
		if err != nil {
			return nil, err
		}
		matches = filterNonMainWorktrees(matches)
		if len(matches) == 0 {
			return nil, fmt.Errorf("no worktree found matching pattern: %s", pattern)
		}
		return matches, nil
	}, func(matches []models.Worktree) ([]models.Worktree, error) {
		return ctx.GetFinder().SelectMultipleWorktrees(matches)
	})
	if err != nil {
		return err
	}

	repo, err := ctx.Git.MainRepository()
	if err != nil {
		return err
	}

	targets := make([]removeTarget, 0, len(toRemove))
	for _, wt := range toRemove {
		targets = append(targets, removeTarget{
			repo:   repo,
			path:   wt.Path,
			branch: wt.Branch,
			label:  wt.Branch,
		})
	}
	return removeTargets(ctx, targets)
}

func filterNonMainWorktrees(worktrees []models.Worktree) []models.Worktree {
	var filtered []models.Worktree
	for _, wt := range worktrees {
		if !wt.IsMain {
			filtered = append(filtered, wt)
		}
	}
	return filtered
}

func removeGlobalWorktree(ctx *CommandContext, args []string) error {
	entries, err := discovery.DiscoverGlobalWorktrees(ctx.Config.Worktree.BaseDir)
	if err != nil {
		return fmt.Errorf("failed to discover worktrees: %w", err)
	}

	if len(entries) == 0 {
		return fmt.Errorf("no worktrees found in %s", ctx.Config.Worktree.BaseDir)
	}

	// Filter out main worktrees
	var nonMainEntries []*discovery.GlobalWorktreeEntry
	for _, entry := range entries {
		if !entry.IsMain {
			nonMainEntries = append(nonMainEntries, entry)
		}
	}

	if len(nonMainEntries) == 0 {
		return fmt.Errorf("no removable worktrees found")
	}

	toRemove, err := resolveRemovePatterns(args, nonMainEntries, func(pattern string) ([]*discovery.GlobalWorktreeEntry, error) {
		matches := discovery.FilterGlobalWorktrees(nonMainEntries, pattern)
		if len(matches) == 0 {
			return nil, fmt.Errorf("no worktree matches pattern: %s", pattern)
		}
		return matches, nil
	}, func(candidates []*discovery.GlobalWorktreeEntry) ([]*discovery.GlobalWorktreeEntry, error) {
		worktrees := discovery.ConvertToWorktreeModels(candidates, true)
		selected, err := ctx.GetGlobalFinder().SelectMultipleWorktrees(worktrees)
		if err != nil {
			return nil, err
		}
		selectedPaths := make(map[string]bool)
		for _, wt := range selected {
			selectedPaths[wt.Path] = true
		}
		var chosen []*discovery.GlobalWorktreeEntry
		for _, entry := range candidates {
			if selectedPaths[entry.Path] {
				chosen = append(chosen, entry)
			}
		}
		return chosen, nil
	})
	if err != nil {
		return err
	}

	targets := make([]removeTarget, 0, len(toRemove))
	for _, entry := range toRemove {
		repo, err := git.New(entry.Path).MainRepository()
		if err != nil {
			return fmt.Errorf("failed to find the repository of %s: %w", entry.Path, err)
		}
		targets = append(targets, removeTarget{
			repo:   repo,
			path:   entry.Path,
			branch: entry.Branch,
			label:  fmt.Sprintf("%s:%s", entry.RepositoryInfo.Repository, entry.Branch),
		})
	}
	return removeTargets(ctx, targets)
}

// resolveRemovePatterns resolves each pattern independently before any worktree
// is removed. A single match is selected directly; ambiguous patterns retain
// the existing interactive selection. A missing match or cancelled selection
// aborts the entire command.
func resolveRemovePatterns[T any](args []string, all []T, match func(string) ([]T, error), choose func([]T) ([]T, error)) ([]T, error) {
	selectMatches := func(matches []T) ([]T, error) {
		selected, err := choose(matches)
		if err != nil || len(selected) == 0 {
			return nil, fmt.Errorf("worktree selection cancelled")
		}
		return selected, nil
	}
	if len(args) == 0 {
		return selectMatches(all)
	}

	var selected []T
	for _, pattern := range args {
		if pattern == "" {
			return nil, fmt.Errorf("worktree pattern must not be empty")
		}
		matches, err := match(pattern)
		if err != nil {
			return nil, err
		}
		if len(matches) > 1 {
			matches, err = selectMatches(matches)
			if err != nil {
				return nil, err
			}
		}
		selected = append(selected, matches...)
	}
	return selected, nil
}

// removeTarget is a worktree selected for removal.
type removeTarget struct {
	repo   *git.Git // main repository, which outlives the worktree
	path   string
	branch string
	label  string
}

// branchToDelete returns the branch to delete with the worktree, or "" for none.
func (t removeTarget) branchToDelete() string {
	detached := t.branch == "HEAD"
	if !deleteBranch || detached {
		return ""
	}
	return t.branch
}

// removeTargets removes every target and returns the failures joined.
func removeTargets(ctx *CommandContext, targets []removeTarget) error {
	// A worktree may have matched several patterns. Remove it (and optionally
	// its branch) only once, including when previewing the deletion.
	seen := make(map[string]bool, len(targets))
	targets = slices.DeleteFunc(targets, func(t removeTarget) bool {
		duplicate := seen[t.path]
		seen[t.path] = true
		return duplicate
	})

	// A worktree that contains another one can only be removed after it.
	slices.SortStableFunc(targets, func(a, b removeTarget) int {
		return len(b.path) - len(a.path)
	})

	if removeDryRun {
		fmt.Println("Would remove the following worktrees:")
		for _, t := range targets {
			fmt.Printf("  %s (%s)\n", t.label, t.path)
			if branch := t.branchToDelete(); branch != "" {
				fmt.Printf("    - Would delete branch: %s\n", branch)
			}
		}
		return nil
	}

	var errs []error
	for _, t := range targets {
		if err := t.repo.RemoveWorktree(t.path, removeForce); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.label, err))
			continue
		}
		ctx.Printer.PrintSuccess(fmt.Sprintf("Removed worktree: %s", t.label))
		if reg, err := registry.New(); err == nil {
			_ = reg.Unregister(t.path)
		}

		if branch := t.branchToDelete(); branch != "" {
			if err := t.repo.DeleteBranch(branch, forceDeleteBranch); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", t.label, err))
				continue
			}
			ctx.Printer.PrintSuccess(fmt.Sprintf("Deleted branch: %s", branch))
		}
	}
	return errors.Join(errs...)
}
