package main

import (
	"os"
	"path/filepath"
	"testing"
)

// inRepoStoreWithBareWorktree is a main checkout with an in-repo store that git
// ignores, as this repo's own is, and a linked worktree that therefore has no
// .wipnote/ of its own.
func inRepoStoreWithBareWorktree(t *testing.T) (main, wt string) {
	t.Helper()
	p := newExternalProject(t)
	if err := createSubdirs(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.code, ".git", "info", "exclude"), []byte("/.wipnote/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt = filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "w", wt)
	if _, err := os.Stat(filepath.Join(wt, ".wipnote")); err == nil {
		t.Fatal("the worktree has its own .wipnote/")
	}
	return p.code, wt
}

// A dev or worktree launch passes the worktree as ProjectRoot and the main
// checkout as WipnoteRoot. With no store in the worktree, launch state must go
// to the main checkout's store, not to a worktree every writer now refuses.
func TestLaunchRoots_WorktreeWithoutStoreUsesMainStore(t *testing.T) {
	main, wt := inRepoStoreWithBareWorktree(t)
	for name, got := range map[string]string{
		"launchStateRoot":           launchStateRoot(main, wt),
		"launchStateRoot unset":     launchStateRoot("", wt),
		"launchRoot":                launchRoot(main, wt),
		"launchRoot unset":          launchRoot("", wt),
		"claudeEnvProjectDir":       claudeEnvProjectDir(LaunchOpts{ProjectRoot: wt}),
		"codex effectiveProjectDir": codexLaunchOpts{ProjectRoot: wt}.effectiveProjectDir(),
	} {
		if got != main {
			t.Errorf("%s = %s, want the main checkout's store %s", name, got, main)
		}
	}
}

// A delegate worker's --work-dir may sit outside the repo; its launch state
// still belongs in the store the launcher named.
func TestLaunchStateRoot_WorkDirOutsideRepoUsesNamedStore(t *testing.T) {
	main, wt := inRepoStoreWithBareWorktree(t)
	work := filepath.Join(filepath.Dir(wt), "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := launchStateRoot(main, work); got != main {
		t.Fatalf("launchStateRoot = %s, want the named store %s", got, main)
	}
}

// The first-launch notice wrote its marker into any .wipnote/, a stray one
// included (bug-3b6dcfb8).
func TestMaybeShowOtelNotice_StrayFolderGetsNoMarker(t *testing.T) {
	p := newExternalProject(t)
	t.Setenv("WIPNOTE_OTEL_ENABLED", "")
	if err := os.MkdirAll(filepath.Join(p.code, ".wipnote", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	MaybeShowOtelNotice(p.code)
	if _, err := os.Stat(otelNoticeMarkerPath(p.code)); err == nil {
		t.Fatal("the notice marker was written into a stray .wipnote/")
	}
}
