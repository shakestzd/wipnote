package hooks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// The workshop (~/.wipnote/workshop/<project>/<name>/) holds drafts and tools
// that agents write with their normal tools. It has .wipnote/ in its path and is
// no store, so both store guards let it through, and only it: a project's own
// .wipnote/workshop/ is still store content.

// inWorkshopEntry reports whether target is a workshop entry or a path in one.
// The workshop itself and a whole project's folder are not, so one command
// cannot remove them. A relative path is not, because the guard does not know
// the folder it starts from. A path with a variable, a command or a brace list
// is not, because any of them can hide a "..". Links count: a path that reads
// like one in the entry and ends elsewhere is not in it.
func inWorkshopEntry(target string) bool {
	if home, err := os.UserHomeDir(); err == nil {
		for _, prefix := range []string{"~/", "$HOME/", "${HOME}/"} {
			if rest, ok := strings.CutPrefix(target, prefix); ok {
				target = home + "/" + rest
				break
			}
		}
	}
	if !filepath.IsAbs(target) || strings.ContainsAny(target, "$`{") {
		return false
	}
	workshop := paths.WorkshopDir()
	rel, err := filepath.Rel(workshop, target)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if err != nil || !filepath.IsLocal(rel) || len(parts) < 2 {
		return false
	}
	realWorkshop, ok := followLinks(workshop)
	realTarget, okTarget := followLinks(target)
	if !ok || !okTarget {
		return false
	}
	// The entry by its name, so an entry that is itself a link is refused.
	rel, err = filepath.Rel(filepath.Join(realWorkshop, parts[0], parts[1]), realTarget)
	return err == nil && filepath.IsLocal(rel)
}

// followLinks is where a write to the absolute path really ends: every link in
// the part that exists is resolved, and the rest is added as it stands. It goes
// element by element and does not clean path first, because a ".." after a link
// leaves the folder the link names. ok is false when a link leads nowhere or in
// a circle, or a folder cannot be read.
func followLinks(path string) (real string, ok bool) {
	real = string(filepath.Separator)
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		next := filepath.Join(real, part) // "" and "." stay, ".." goes up
		info, err := os.Lstat(next)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "", false
		case info.Mode()&fs.ModeSymlink != 0:
			if next, err = filepath.EvalSymlinks(next); err != nil {
				return "", false
			}
		}
		real = next
	}
	return real, true
}

// patchStaysInWorkshop reports whether every file an apply_patch body names is
// in a workshop entry.
func patchStaysInWorkshop(patch string) bool {
	touched := applyPatchTouchedPaths(patch)
	return len(touched) > 0 && !slices.ContainsFunc(touched, func(p string) bool { return !inWorkshopEntry(p) })
}

// storeMention matches a path with .wipnote/ in it, as program code quotes one.
var storeMention = regexp.MustCompile(`[^\s'"(),;=]*\.wipnote/[^\s'"(),;]*`)

// codeNamesStore reports whether code names a store path other than a workshop
// entry. With a ".." anywhere in the code, a workshop path counts too, since
// the code may climb out of the entry.
func codeNamesStore(code string) bool {
	climbs := strings.Contains(code, "..")
	return slices.ContainsFunc(storeMention.FindAllString(code, -1), func(p string) bool {
		return climbs || !inWorkshopEntry(p)
	})
}
