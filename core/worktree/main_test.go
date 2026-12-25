package worktree

import (
	"os"
	"testing"
)

// The tests' git must not read the user's own config: a signing rule, a hook
// path or a global ignore file would change what they see.
func TestMain(m *testing.M) {
	_ = os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	_ = os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Exit(m.Run())
}
