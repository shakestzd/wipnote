package worktree

import (
	"fmt"
	"os/exec"
	"strings"
)

// Upstream returns the full name of the ref that branchName tracks, or "".
func Upstream(repoRoot, branchName string) string {
	out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--symbolic-full-name", branchName+"@{upstream}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// SetUpstream makes branchName track the ref upstream, so git pull works in it.
func SetUpstream(repoRoot, branchName, upstream string) error {
	if out, err := git(repoRoot, "branch", "--set-upstream-to="+upstream, branchName); err != nil {
		return fmt.Errorf("set the upstream of %s: %w\n%s", branchName, err, out)
	}
	return nil
}
