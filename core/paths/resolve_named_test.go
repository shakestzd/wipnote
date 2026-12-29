package paths_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// namings are the three ways a session names its project.
var namings = map[string]func(t *testing.T, dir string){
	"WIPNOTE_PROJECT_DIR": func(t *testing.T, dir string) { t.Setenv("WIPNOTE_PROJECT_DIR", dir) },
	"CLAUDE_PROJECT_DIR": func(t *testing.T, dir string) {
		t.Setenv("CLAUDE_PROJECT_DIR", dir)
		t.Setenv("WIPNOTE_SESSION_ID", "s1")
	},
	"session hint": func(t *testing.T, dir string) {
		paths.WriteSessionHint(namedSession, dir)
		t.Cleanup(func() { paths.CleanupSessionHint(namedSession) })
	},
}

const namedSession = "test-named-project"

// resolveNamed resolves for a session that names its project while its
// working folder is cwd.
func resolveNamed(cwd string) (string, error) {
	return paths.ResolveProjectDir(paths.ProjectDirOptions{EventCWD: cwd, SessionID: namedSession})
}

// A session names a project whose store moved, and the old folder is gone.
// It gets the moved store, also when its working folder is another project.
func TestResolve_NamedMovedProjectNeverSelectsAnother(t *testing.T) {
	for how, name := range namings {
		t.Run(how, func(t *testing.T) {
			base := externalEnv(t)
			repo := newRepo(t, filepath.Join(base, "repo"))
			other := newRepo(t, filepath.Join(base, "other"))
			mkStore(t, other)
			root, err := paths.MoveStoreToExternal(repo, ".wipnote", nil)
			if err != nil {
				t.Fatal(err)
			}
			name(t, repo)
			if got, err := resolveNamed(other); err != nil || got != root {
				t.Errorf("resolved %s, %v; want the moved store %s", got, err, root)
			}
		})
	}
}

// A named folder below a project, and one an app store serves, name that
// project. Neither holds a .wipnote of its own.
func TestResolve_NamedFolderUsesTheStoreThatServesIt(t *testing.T) {
	base := externalEnv(t)
	other := newRepo(t, filepath.Join(base, "other"))
	mkStore(t, other)
	inRepo := newRepo(t, filepath.Join(base, "inrepo"))
	mkStore(t, inRepo)
	sub := filepath.Join(inRepo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	served := newRepo(t, filepath.Join(base, "served"))
	shadow := createStore(t, served)
	for dir, want := range map[string]string{sub: inRepo, served: shadow} {
		t.Setenv("WIPNOTE_PROJECT_DIR", dir)
		if got, err := resolveNamed(other); err != nil || got != want {
			t.Errorf("naming %s resolved %s, %v; want %s", dir, got, err, want)
		}
	}
}

// A named folder that no store serves is an error that names it. The folder
// comes back with the error, so a hook that drops the error acts on no other
// project.
func TestResolve_NamedFolderWithNoStoreFails(t *testing.T) {
	for how, name := range namings {
		t.Run(how, func(t *testing.T) {
			base := externalEnv(t)
			other := newRepo(t, filepath.Join(base, "other"))
			mkStore(t, other)
			named := newRepo(t, filepath.Join(base, "named"))
			name(t, named)
			got, err := resolveNamed(other)
			if !errors.Is(err, paths.ErrNoStore) || !strings.Contains(err.Error(), named) || !strings.Contains(err.Error(), how) {
				t.Errorf("error = %v, want one that names %s and %s", err, how, named)
			}
			if got != named {
				t.Errorf("resolved %q, want the named folder %q", got, named)
			}
		})
	}
}

// A named app store whose code root is gone is an error too.
func TestResolve_NamedStoreWithoutItsCodeRootFails(t *testing.T) {
	base := externalEnv(t)
	other := newRepo(t, filepath.Join(base, "other"))
	mkStore(t, other)
	repo := newRepo(t, filepath.Join(base, "repo"))
	shadow := createStore(t, repo)
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIPNOTE_PROJECT_DIR", shadow)
	if got, err := resolveNamed(other); err == nil || got != shadow || !strings.Contains(err.Error(), shadow) {
		t.Errorf("resolved %q, %v; want an error that names %s", got, err, shadow)
	}
}

// The working folder holds a store and the named folder has none. The named
// folder must not resolve to the working folder through an empty path.
func TestResolve_NamedFolderWithNoStoreIgnoresTheWorkingFolder(t *testing.T) {
	base := externalEnv(t)
	other := newRepo(t, filepath.Join(base, "other"))
	mkStore(t, other)
	named := newRepo(t, filepath.Join(base, "named"))
	t.Chdir(other)
	t.Setenv("WIPNOTE_PROJECT_DIR", named)
	got, err := paths.ResolveProjectDir(paths.ProjectDirOptions{})
	if !errors.Is(err, paths.ErrNoStore) || got != named {
		t.Errorf("resolved %q, %v; want %q and ErrNoStore", got, err, named)
	}
}
