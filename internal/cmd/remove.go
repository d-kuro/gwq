package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/d-kuro/gwq/internal/discovery"
	"github.com/d-kuro/gwq/internal/finder"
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
	Use:     "remove [pattern]",
	Aliases: []string{"rm"},
	Short:   "Delete worktree",
	Long: `Delete a worktree from the repository.

If no pattern is provided, shows a fuzzy finder to select the worktree.
The pattern can match against branch name or path.

By default, only the worktree directory is removed and the branch is preserved.
Use -b flag to also delete the branch after removing the worktree.

When run inside a git repository, shows worktrees for the current repository.
When run outside a git repository, shows all worktrees from the configured base directory.
Use -g flag to always show all worktrees from the base directory.`,
	Example: `  # Select and delete using fuzzy finder
  gwq remove

  # Delete by pattern matching
  gwq remove feature/old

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
			return getGlobalWorktreeCompletions(cmd, args, toComplete)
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

	var toRemove []models.Worktree

	if len(args) > 0 {
		// Get all matching worktrees
		matches, err := ctx.WorktreeManager.GetMatchingWorktrees(args[0])
		if err != nil {
			return err
		}

		// Filter out main worktrees
		var nonMainMatches []models.Worktree
		for _, wt := range matches {
			if !wt.IsMain {
				nonMainMatches = append(nonMainMatches, wt)
			}
		}

		if len(nonMainMatches) == 0 {
			return fmt.Errorf("no worktree found matching pattern: %s", args[0])
		} else if len(nonMainMatches) == 1 {
			toRemove = nonMainMatches
		} else {
			// Multiple matches - use fuzzy finder
			selected, err := ctx.GetFinder().SelectMultipleWorktrees(nonMainMatches)
			if err != nil {
				return fmt.Errorf("worktree selection cancelled")
			}
			toRemove = selected
		}
	} else {
		selected, err := ctx.GetFinder().SelectMultipleWorktrees(nonMainWorktrees)
		if err != nil {
			return fmt.Errorf("worktree selection cancelled")
		}
		toRemove = selected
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

	var toRemove []*discovery.GlobalWorktreeEntry

	if len(args) > 0 {
		// Pattern matching
		pattern := strings.ToLower(args[0])
		var matches []*discovery.GlobalWorktreeEntry

		for _, entry := range nonMainEntries {
			branchLower := strings.ToLower(entry.Branch)
			var repoName string
			if entry.RepositoryInfo != nil {
				repoName = strings.ToLower(entry.RepositoryInfo.Repository)
			}

			// Match against branch name, path, repo name, or repo:branch pattern
			if strings.Contains(branchLower, pattern) ||
				strings.Contains(strings.ToLower(entry.Path), pattern) ||
				strings.Contains(repoName, pattern) ||
				strings.Contains(repoName+":"+branchLower, pattern) {
				matches = append(matches, entry)
			}
		}

		if len(matches) == 0 {
			return fmt.Errorf("no worktree matches pattern: %s", args[0])
		} else if len(matches) == 1 {
			toRemove = matches
		} else {
			// Multiple matches - use fuzzy finder
			worktrees := discovery.ConvertToWorktreeModels(matches, true)

			// Create a temporary git instance for finder
			g, _ := git.NewFromCwd()
			if g == nil {
				g = &git.Git{}
			}

			f := finder.NewWithUI(g, &ctx.Config.Finder, &ctx.Config.UI)
			selected, err := f.SelectMultipleWorktrees(worktrees)
			if err != nil {
				return fmt.Errorf("worktree selection cancelled")
			}

			// Map selected worktrees back to entries
			selectedPaths := make(map[string]bool)
			for _, wt := range selected {
				selectedPaths[wt.Path] = true
			}

			for _, entry := range matches {
				if selectedPaths[entry.Path] {
					toRemove = append(toRemove, entry)
				}
			}
		}
	} else {
		// No pattern - show all in fuzzy finder
		worktrees := discovery.ConvertToWorktreeModels(nonMainEntries, true)

		// Use global finder for selection
		f := ctx.GetGlobalFinder()
		selected, err := f.SelectMultipleWorktrees(worktrees)
		if err != nil {
			return fmt.Errorf("worktree selection cancelled")
		}

		// Map selected worktrees back to entries
		selectedPaths := make(map[string]bool)
		for _, wt := range selected {
			selectedPaths[wt.Path] = true
		}

		for _, entry := range nonMainEntries {
			if selectedPaths[entry.Path] {
				toRemove = append(toRemove, entry)
			}
		}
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
