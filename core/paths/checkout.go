package paths

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Checkout is the root of the checkout that holds dir, and of its main worktree,
// for the settings of a session in dir. Unlike for a store, a submodule is a
// checkout of its own, and a bare repository has no main worktree: main is "".
// Both are "" without an error where dir is in no repo.
func Checkout(dir string) (root, main string, err error) {
	tree, err := workTreeOf(dir)
	if tree.top == "" {
		return "", "", err
	}
	common := tree.commonDir
	if !filepath.IsAbs(common) {
		if common, err = filepath.Abs(filepath.Join(dir, common)); err != nil {
			return "", "", err
		}
	}
	// git's list of worktrees names the git dir of a submodule, not its folder.
	moved, err := gitConfig(dir, common, "core.worktree")
	if err != nil {
		return tree.top, tree.top, fmt.Errorf("find the main checkout of %s: %s", dir, gitMessage(err))
	}
	bare, err := gitConfig(dir, common, "--bool", "core.bare")
	if err != nil {
		return tree.top, tree.top, fmt.Errorf("find the main checkout of %s: %s", dir, gitMessage(err))
	}
	switch {
	case bare == "true":
		main = ""
	case moved != "":
		if !filepath.IsAbs(moved) {
			moved = filepath.Join(common, moved)
		}
		main = realDir(moved)
	default:
		main, err = mainRootOf(dir, common, tree.top)
	}
	s := tree.scope(main)
	return s.TopLevel, s.MainRoot, err
}

// workTree is the work tree that git finds for a folder. super is the one of the
// superproject, for a submodule.
type workTree struct{ super, top, commonDir string }

// workTreeOf is empty, without an error, where dir is in no work tree.
func workTreeOf(dir string) (workTree, error) {
	if dir == "" {
		return workTree{}, nil
	}
	out, err := gitOutput(dir, "rev-parse", "--show-superproject-working-tree", "--show-toplevel", "--git-common-dir")
	if err != nil {
		if outsideWorkTree(dir, err) {
			return workTree{}, nil
		}
		return workTree{}, fmt.Errorf("find the git repository of %s: %s", dir, gitMessage(err))
	}
	lines := strings.Split(out, "\n")
	if len(lines) == 2 { // no superproject, so git printed no line for it
		lines = append([]string{""}, lines...)
	}
	if len(lines) != 3 || lines[1] == "" {
		return workTree{}, fmt.Errorf("find the git repository of %s: git gave no work tree", dir)
	}
	return workTree{lines[0], realDir(lines[1]), lines[2]}, nil
}

// scope is empty for a repo rooted at $HOME, as scopeOf tells.
func (t workTree) scope(main string) repoScope {
	if IsHomeDir(t.top) || IsHomeDir(main) {
		return repoScope{}
	}
	return repoScope{TopLevel: t.top, MainRoot: main}
}
