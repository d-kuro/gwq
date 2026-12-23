package cmd

import (
	"os"
	"testing"
)

// TestMain keeps the tests out of the repository of a caller such as
// `git rebase --exec`, which sets GIT_DIR.
func TestMain(m *testing.M) {
	for _, name := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		_ = os.Unsetenv(name)
	}
	os.Exit(m.Run())
}
