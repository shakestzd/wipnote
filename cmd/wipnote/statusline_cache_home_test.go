//go:build !integration

package main

import (
	"path/filepath"
	"testing"
)

// TestStatuslineCachePath_NeverRealHome guards the temp-HOME redirect in
// TestMain. The status file falls back to the home folder when
// WIPNOTE_CACHE_DIR is unset, so without that redirect a test that starts a
// work item can leave a file in the developer's own home folder.
//
// The build tag matches the TestMain it guards: an integration build has no
// HOME redirect to check.
func TestStatuslineCachePath_NeverRealHome(t *testing.T) {
	t.Setenv("WIPNOTE_CACHE_DIR", "")

	path := statuslineCachePath(t.TempDir())
	if path == "" {
		t.Fatal("statuslineCachePath returned no path")
	}
	if resolvedPath(filepath.Dir(path)) == resolvedPath(homeBeforeRedirect) {
		t.Fatalf("status file %s is in the real home folder; TestMain must redirect HOME", path)
	}
}
