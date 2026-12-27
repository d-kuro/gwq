package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/d-kuro/gwq/pkg/models"
)

func TestCollectAll_IsCurrent(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir()) // git reports resolved paths
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"feat", "feat-login/sub", "repo/worktrees/nested"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "feat-login/sub"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	var worktrees []models.Worktree
	for _, dir := range []string{"repo", "feat", "feat-login", "repo/worktrees/nested", "deleted"} {
		worktrees = append(worktrees, models.Worktree{Branch: dir, Path: filepath.Join(root, dir)})
	}

	tests := []struct {
		name string
		dir  string
		want []string
	}{
		{"root of a worktree", "feat", []string{"feat"}},
		{"name starts with the name of another worktree", "feat-login", []string{"feat-login"}},
		{"subdirectory", "feat-login/sub", []string{"feat-login"}},
		{"worktree that contains another one", "repo", []string{"repo"}},
		{"worktree inside another one", "repo/worktrees/nested", []string{"repo/worktrees/nested"}},
		{"symlink into a worktree", "link", []string{"feat-login"}},
		{"different letter case", "FEAT", []string{"feat"}},
		{"outside of all worktrees", ".", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(root, tt.dir)
			if _, err := os.Stat(dir); tt.dir == "FEAT" && os.IsNotExist(err) {
				t.Skip("the file system is case-sensitive")
			}
			t.Chdir(dir)

			statuses, err := NewStatusCollector(false, false).CollectAll(t.Context(), worktrees)
			if err != nil {
				t.Fatal(err)
			}

			var got []string
			for _, s := range statuses {
				if s.IsCurrent {
					got = append(got, s.Branch)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("current worktrees = %v, want %v", got, tt.want)
			}
		})
	}
}
