package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// A session names its own folder, which has no store yet. The first command
// and a launch there still make that project's app store.
func TestNamedFolderWithoutStore_GetsItsOwnStore(t *testing.T) {
	for name, run := range map[string]func() error{
		"command": func() error { _, err := findWipnoteDir(); return err },
		"launch":  ensureLauncherStore,
	} {
		t.Run(name, func(t *testing.T) {
			p := newExternalProject(t)
			t.Setenv("WIPNOTE_PROJECT_DIR", p.code)
			if err := run(); err != nil {
				t.Fatal(err)
			}
			if owner := paths.StoreOwnerFor(p.code); owner != paths.ShadowRootFor(p.code) {
				t.Errorf("the project's store is %q", owner)
			}
		})
	}
}

// A session names another folder that no store serves. The command fails with
// that path, and uses or makes no store for the working folder.
func TestNamedFolderWithoutStore_FailsInAnotherProject(t *testing.T) {
	p := newExternalProject(t)
	named := filepath.Join(p.base, "named")
	if err := os.MkdirAll(named, 0o755); err != nil {
		t.Fatal(err)
	}
	extGit(t, named, "init", "-q")
	t.Setenv("WIPNOTE_PROJECT_DIR", named)
	for name, run := range map[string]func() error{
		"command": func() error { _, err := findWipnoteDir(); return err },
		"launch":  ensureLauncherStore,
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), named) {
			t.Errorf("%s: error = %v, want one that names %s", name, err, named)
		}
	}
	if owner := paths.StoreOwnerFor(p.code); owner != "" {
		t.Errorf("a store was made for the working folder: %s", owner)
	}
}
