package paths_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// forgeMarker writes the file that marks an app-owned store's folder into dir.
func forgeMarker(t *testing.T, dir, code string) {
	t.Helper()
	js, err := json.Marshal(map[string]string{"kind": "wipnote-external-store", "code_root": code})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, paths.ProjectFileName), js, 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantWorkerDirs(t *testing.T, name, owner, store, marker, code string) {
	t.Helper()
	if got := paths.WorkerStoreMarker(owner); got != marker {
		t.Errorf("%s: WorkerStoreMarker = %q, want %q", name, got, marker)
	}
	if got := paths.WorkerStoreDir(owner); got != store {
		t.Errorf("%s: WorkerStoreDir = %q, want %q", name, got, store)
	}
	if got := paths.WorkerCodeRoot(owner); got != code {
		t.Errorf("%s: WorkerCodeRoot = %q, want %q", name, got, code)
	}
}

// The store is the .wipnote folder, also for an app-owned one: its shadow root
// is a git repository, whose config and hooks no worker may write. wipnote
// finds that store by the project.json beside it.
func TestWorkerDirs_NameTheStoreAndItsCode(t *testing.T) {
	base := externalEnv(t)
	repo := newRepo(t, filepath.Join(base, "repo"))
	wantWorkerDirs(t, "no store", repo, "", "", repo)
	shadow := createStore(t, repo)
	wantWorkerDirs(t, "app-owned", shadow, filepath.Join(shadow, ".wipnote"), filepath.Join(shadow, paths.ProjectFileName), repo)
	mkStore(t, repo)
	wantWorkerDirs(t, "in-repo", repo, filepath.Join(repo, ".wipnote"), "", repo)
	wantWorkerDirs(t, "no owner", "", "", "", "")
}

// A checkout can hold a project.json of its own. Believed, it would open the
// whole checkout, and name any repository as the project's code.
func TestWorkerDirs_DoNotBelieveAMarkerOutsideTheAppsFolder(t *testing.T) {
	base := externalEnv(t)
	repo, other := newRepo(t, filepath.Join(base, "repo")), newRepo(t, filepath.Join(base, "other"))
	mkStore(t, repo)
	forgeMarker(t, repo, other)
	wantWorkerDirs(t, "marker in a checkout", repo, filepath.Join(repo, ".wipnote"), "", repo)

	mkdirs(t, paths.ProjectsDir())
	linked := filepath.Join(paths.ProjectsDir(), "linked")
	if err := os.Symlink(repo, linked); err != nil {
		t.Fatal(err)
	}
	wantWorkerDirs(t, "a link that leads out of the app's folder", linked, "", "", linked)
}

// A store that is a link could open whatever it points at, up to the home
// folder, and the home folder's own .wipnote belongs to the application.
func TestWorkerStoreDir_RefusesALinkAndTheHomeFolder(t *testing.T) {
	base := externalEnv(t)
	repo, other := newRepo(t, filepath.Join(base, "repo")), newRepo(t, filepath.Join(base, "other"))
	mkStore(t, other)
	if err := os.Symlink(filepath.Join(other, ".wipnote"), filepath.Join(repo, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	if got := paths.WorkerStoreDir(repo); got != "" {
		t.Errorf("a linked store: %q, want none", got)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	mkStore(t, home)
	if got := paths.WorkerStoreDir(home); got != "" {
		t.Errorf("the home folder: %q, want none", got)
	}
}
