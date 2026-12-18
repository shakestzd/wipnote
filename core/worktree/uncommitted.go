package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Uncommitted says what a checkout holds that no commit has. Every caller that
// removes a worktree judges it with this, so none misses a kind of edit.
type Uncommitted struct {
	Tracked   bool // edits git status shows, or Hidden
	Untracked bool
	Hidden    bool // edits git status leaves out (HiddenEdits)
}

// hiddenReason is what a person reads when Hidden keeps a worktree.
const hiddenReason = "edits hidden by assume-unchanged or skip-worktree"

// Any reports whether removing the checkout would lose something.
func (u Uncommitted) Any() bool { return u.Tracked || u.Untracked }

// UncommittedWork reads the uncommitted work in the checkout at path.
func UncommittedWork(path string) (Uncommitted, error) {
	var u Uncommitted
	status, err := gitOutput(path, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return u, fmt.Errorf("git status: %w", err)
	}
	for line := range strings.SplitSeq(status, "\n") {
		if strings.HasPrefix(line, "?? ") {
			u.Untracked = true
		} else if strings.TrimSpace(line) != "" {
			u.Tracked = true
		}
	}
	hidden, err := HiddenEdits(path)
	if err != nil {
		return u, err
	}
	if len(hidden) > 0 {
		u.Tracked, u.Hidden = true, true
	}
	return u, nil
}

// HiddenEdits lists the tracked files that differ from the index at path while
// an assume-unchanged or skip-worktree flag hides them. Git status does not
// show them, and git worktree remove deletes them. A skip-worktree file that is
// absent is a sparse checkout, not an edit.
func HiddenEdits(path string) ([]string, error) {
	flagged, err := flaggedFiles(path)
	if err != nil || len(flagged) == 0 {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "wipnote-index-")
	if err != nil {
		return nil, fmt.Errorf("check hidden edits: %w", err)
	}
	defer os.RemoveAll(dir)
	// A new index of just these files has no flags and no cached file times,
	// so git compares content, with its own rules for line endings and links.
	index := filepath.Join(dir, "index")
	if _, err := indexGit(path, index, strings.Join(flagged, ""), "update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	out, err := indexGit(path, index, "", "diff", "--name-only", "-z", "--no-ext-diff", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}

// flaggedFiles lists the files whose edits git would not report, each as an
// update-index --index-info record. In ls-files -v a lower-case tag is
// assume-unchanged, and S is skip-worktree.
func flaggedFiles(path string) ([]string, error) {
	out, err := exec.Command("git", "-C", path, "ls-files", "-v", "-s", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("check hidden edits: list tracked files: %w", err)
	}
	var flagged []string
	for line := range strings.SplitSeq(string(out), "\x00") {
		tag, record, _ := strings.Cut(line, " ")
		if tag != "S" && tag == strings.ToUpper(tag) {
			continue
		}
		if strings.EqualFold(tag, "S") {
			_, name, _ := strings.Cut(record, "\t")
			_, err := os.Lstat(filepath.Join(path, filepath.FromSlash(name)))
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				continue
			}
		}
		flagged = append(flagged, record+"\x00")
	}
	return flagged, nil
}

// indexGit runs git at path against the index file index. The settings that
// would flag files again or write beside the real index are off.
func indexGit(path, index, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", path, "-c", "core.fsmonitor=false", "-c", "core.splitIndex=false",
		"-c", "core.ignoreStat=false", "-c", "diff.autoRefreshIndex=true"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
	cmd.Stdin = strings.NewReader(stdin)
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("check hidden edits: git %s: %w %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return string(out), nil
}
