package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// worktreesExcludeLine is what keeps .claude/worktrees out of git status.
const worktreesExcludeLine = "/.claude/worktrees/"

// ExcludeWorktreesDir keeps .claude/worktrees from dirtying a repo served by an
// external store, whose promise is that the repo stays clean. It writes to the
// repo's own info/exclude, unless the repo already ignores the folder. An
// in-repo store's repo manages its own ignore rules and is left alone.
func ExcludeWorktreesDir(repoRoot string) {
	if paths.ExternalStoreFor(repoRoot) == "" {
		return
	}
	if _, err := git(repoRoot, "check-ignore", "-q", ".claude/worktrees/x"); err == nil {
		return
	}
	_ = AddInfoExclude(repoRoot, worktreesExcludeLine) // best effort: the folder only shows in git status
}

// AddInfoExclude adds line to the repo's own info/exclude, which git never
// commits, unless it is there already.
func AddInfoExclude(repoRoot, line string) error {
	commonDir, err := git(repoRoot, "rev-parse", "--git-common-dir")
	if err != nil {
		return fmt.Errorf("find the git folder of %s: %w", repoRoot, err)
	}
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(repoRoot, commonDir)
	}
	path := filepath.Join(commonDir, "info", "exclude")
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, have := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(have) == line {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString("\n" + line + "\n")
	return errors.Join(err, f.Close())
}
