package git

import (
	"os/exec"
	"slices"
	"strings"
)

// repoVars are the variables that tie git to one repository, as listed by
// `git rev-parse --local-env-vars`. GIT_CONFIG_PARAMETERS and GIT_CONFIG_COUNT
// are left out because they hold the user's `git -c` options, which git itself
// passes on when it runs in another repository such as a submodule.
var repoVars = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_COMMON_DIR",
	"GIT_CONFIG",
	"GIT_DIR",
	"GIT_GRAFT_FILE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_OBJECT_DIRECTORY",
	"GIT_PREFIX",
	"GIT_REPLACE_REF_BASE",
	"GIT_SHALLOW_FILE",
	"GIT_WORK_TREE",
}

// DropInheritedRepo makes cmd find its repository from cmd.Dir. Without it,
// git uses the repository that gwq's own caller named, for example when gwq
// runs as a git alias in a linked worktree. Set cmd.Dir and cmd.Env first.
func DropInheritedRepo(cmd *exec.Cmd) {
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(repoVars, name)
	})
}
