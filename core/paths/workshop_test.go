package paths_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

func TestWorkshopDir_IsInTheAppHomeOutsideProjects(t *testing.T) {
	base := externalEnv(t)
	if got, want := paths.WorkshopDir(), filepath.Join(base, "home", ".wipnote", "workshop"); got != want {
		t.Fatalf("WorkshopDir = %s, want %s", got, want)
	}
}

// Every folder of one project gives one name: the root, a subfolder, a linked
// worktree and the project's shadow root.
func TestWorkshopProject_OneNamePerCodeRoot(t *testing.T) {
	base := externalEnv(t)
	repo := newRepo(t, filepath.Join(base, "code"))
	mustGit(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	wt := filepath.Join(base, "wt")
	mustGit(t, repo, "worktree", "add", "-q", wt)
	sub := filepath.Join(repo, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	want, root := paths.WorkshopProject(repo)
	if root != repo || !strings.Contains(want, "-code") || strings.ContainsAny(want, "/ ._") {
		t.Fatalf("WorkshopProject = %q, %q", want, root)
	}
	shadow := createStore(t, repo)
	for _, dir := range []string{repo, sub, wt, shadow} {
		if got, gotRoot := paths.WorkshopProject(dir); got != want || gotRoot != repo {
			t.Errorf("WorkshopProject(%s) = %q, %q; want %q, %q", dir, got, gotRoot, want, repo)
		}
	}
}

// Two paths that encode alike (/a-b and /a/b) still get two names, whatever
// was made first.
func TestWorkshopProject_PathsThatEncodeAlikeDiffer(t *testing.T) {
	base := externalEnv(t)
	one, _ := paths.WorkshopProject(newRepo(t, filepath.Join(base, "a-b")))
	two, _ := paths.WorkshopProject(newRepo(t, filepath.Join(base, "a", "b")))
	if one == two {
		t.Fatalf("both projects are named %s", one)
	}
}

func TestWorkshopProject_LongPathFitsAFolderName(t *testing.T) {
	base := externalEnv(t)
	long := filepath.Join(base, strings.Repeat("x", 120), strings.Repeat("y", 120))
	if name, _ := paths.WorkshopProject(newRepo(t, long)); len(name) > 200 {
		t.Fatalf("name is %d characters long", len(name))
	}
}
