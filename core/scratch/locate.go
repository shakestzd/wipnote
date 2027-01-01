package scratch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// This file is the one place that relies on where Claude Code puts a
// scratchpad: <temp root>/claude-<uid>/<encoded folder>/<session>/scratchpad.
// Capture never needs it, because the hook payload names the scratchpad.

// ClaudeTempDir is the folder that holds the user's per-project temp folders.
// override is CLAUDE_CODE_TMPDIR, which replaces the temp root; without it the
// root is /tmp, which on macOS is a link to /private/tmp.
func ClaudeTempDir(override string, uid int) string {
	root := "/tmp"
	if override != "" {
		root = override
	}
	return filepath.Join(realPath(root), "claude-"+strconv.Itoa(uid))
}

// ProjectFolders lists the folders in tempDir named for the project at root,
// for a folder below it (a worktree, usually), or for one of worktrees. The
// project's own folder comes first.
//
// The encoding turns every separator into "-", so a neighbour named
// <project>-something looks like a folder below the project. Locate therefore
// reads only the folder of a session id that the caller knows.
func ProjectFolders(tempDir, root string, worktrees []string) ([]string, error) {
	entries, err := os.ReadDir(tempDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scratch: list temp folders: %w", err)
	}
	names := encodedNames(root)
	exact := names
	for _, w := range worktrees {
		exact = append(exact, encodedNames(w)...)
	}
	var own, rest []string
	for _, d := range entries {
		name := d.Name()
		below := slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(name, n+"-") })
		switch {
		case !d.IsDir():
		case slices.Contains(names, name):
			own = append(own, filepath.Join(tempDir, name))
		case below || slices.Contains(exact, name):
			rest = append(rest, filepath.Join(tempDir, name))
		}
	}
	return append(own, rest...), nil
}

// encodedNames are the folder names for dir as given and with links resolved.
func encodedNames(dir string) []string {
	return []string{paths.EncodeProjectPath(filepath.Clean(dir)), paths.EncodeProjectPath(realPath(dir))}
}

// Locate finds the scratchpads of one session in folders. Those that hold
// files come alone; an empty one is returned only when there is no other.
func Locate(folders []string, sessionID string) []string {
	if !SafeSessionID(sessionID) {
		return nil
	}
	var full, empty []string
	for _, f := range folders {
		pad := filepath.Join(f, sessionID, "scratchpad")
		switch {
		case !isRealDir(pad):
		case dirEmpty(pad):
			empty = append(empty, pad)
		default:
			full = append(full, pad)
		}
	}
	if len(full) == 0 && len(empty) > 0 {
		return empty[:1]
	}
	return full
}

// realPath resolves links in path, or returns it clean when it cannot.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}
