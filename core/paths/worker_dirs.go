package paths

import (
	"os"
	"path/filepath"
)

// A sandboxed worker may be granted folders outside its checkout. The
// functions here name the store that serves it and the project's code, and
// give no store on any doubt: a wrong folder would open files that nobody
// agreed to share.

// WorkerStoreDir is <owner>/.wipnote, the only store folder a worker may write.
// A shadow root is a git repository of its own: a worker that could write all
// of it could turn on hooks that run when wipnote commits there, outside the
// sandbox. A linked .wipnote is refused.
func WorkerStoreDir(owner string) string {
	if !IsStoreOwner(owner) {
		return ""
	}
	store := filepath.Join(realDir(owner), ".wipnote")
	if fi, err := os.Lstat(store); err != nil || !fi.IsDir() {
		return ""
	}
	// In the app's folder, only a shadow root is a project's: not a folder
	// deeper in one, nor a link that leads out of it.
	inApp := underProjectsDir(owner) || holds(ProjectsDir(), filepath.Dir(owner))
	if inApp && !isShadowRoot(owner) || opensHome(store) {
		return ""
	}
	return store
}

// WorkerStoreMarker is the file a worker must read to find owner's store: the
// project.json of a shadow root. An in-repo store needs none.
func WorkerStoreMarker(owner string) string {
	if !isShadowRoot(owner) {
		return ""
	}
	return filepath.Join(realDir(owner), ProjectFileName)
}

// WorkerCodeRoot is CodeRoot, but believes a project.json only in a shadow
// root. A checkout can hold one that names any repository.
func WorkerCodeRoot(owner string) string {
	if isShadowRoot(owner) {
		return CodeRoot(owner)
	}
	return owner
}

// isShadowRoot knows an app-owned store by its place, one folder below
// ProjectsDir: a checkout can hold a project.json of its own.
func isShadowRoot(owner string) bool {
	return IsExternalStore(owner) && filepath.Dir(realDir(owner)) == realDir(ProjectsDir())
}

// opensHome reports a folder that holds $HOME or the app's projects folder, or
// is one of them.
func opensHome(dir string) bool {
	home, err := os.UserHomeDir()
	return err != nil || holds(dir, home) || holds(dir, ProjectsDir())
}

// holds reports whether target is dir or lies below it. It compares the
// folders themselves, so another spelling of a path is still the same folder.
func holds(dir, target string) bool {
	d, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for p := realDir(target); ; p = filepath.Dir(p) {
		if fi, err := os.Stat(p); err == nil && os.SameFile(d, fi) {
			return true
		}
		if filepath.Dir(p) == p {
			return false
		}
	}
}
