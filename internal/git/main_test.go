package git

import (
	"os"
	"testing"
)

// TestMain keeps the tests out of the repository of a caller such as
// `git rebase --exec`, which sets GIT_DIR.
func TestMain(m *testing.M) {
	for _, name := range repoVars {
		_ = os.Unsetenv(name)
	}
	os.Exit(m.Run())
}
