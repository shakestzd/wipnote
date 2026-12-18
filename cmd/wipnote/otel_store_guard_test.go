package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The OTel collector wrote .wipnote/sessions/<id>/ into a code root with no
// store when a launcher bound it there (bug-3b6dcfb8).
func TestOtelCollect_RepoWithNoStoreMakesNothing(t *testing.T) {
	p := newExternalProject(t)
	if _, err := newSessionSinks(p.code, 0).get("sess-1"); err == nil {
		t.Fatal("the shared collector opened a session sink in a repo with no store")
	}
	if err := runOtelCollect("sess-1", p.code, "127.0.0.1:0", true); err == nil {
		t.Fatal("otel-collect ran in a repo with no store")
	}
	if _, err := os.Lstat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Fatal(".wipnote/ appeared in a repo with no store")
	}
}
