package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// commitRecapArtifact stages and commits the recap HTML file at
// .wipnote/recaps/<recapID>.html to the main git repository that contains
// wipnoteDir.
//
// Design mirrors commitWipnoteArtifact: `git -C <repoRoot>` anchors to the
// main repository even when the caller's CWD is inside a linked worktree.
// The per-worktree .wipnote/ gitignore exclusion is bypassed by passing the
// explicit absolute path to `git add --`. Non-fatal: if git is unavailable or
// the commit fails for any reason the function logs to stderr and returns nil.
func commitRecapArtifact(wipnoteDir, recapID string) error {
	repoRoot := filepath.Dir(wipnoteDir)

	absWipnote, err := filepath.Abs(wipnoteDir)
	if err != nil {
		absWipnote = wipnoteDir
	}
	if isTestTmpPath(absWipnote) {
		if os.Getenv("WIPNOTE_DEBUG") == "1" {
			fmt.Fprintf(stderr, "recap autocommit skipped: test temp path: %s\n", absWipnote)
		}
		return nil
	}

	if !isGitRepo(repoRoot) {
		fmt.Fprintf(stderr, "recap autocommit skipped: %s is not inside a git repository\n", repoRoot)
		return nil
	}

	return commitStorePaths(repoRoot, "recap autocommit", "wipnote: recap "+recapID,
		filepath.Join(wipnoteDir, "recaps", recapID+".html"))
}
