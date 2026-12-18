package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/guardprofile"
)

// Guard setup handed the code root of a project an app-owned store serves
// wrote .wipnote/guard-profile.yaml into the repo, and that one file then hid
// the store (bug-3b6dcfb8). It must use the store that serves the project.
func TestGuardSetup_CodeRootWritesProfileToShadowRoot(t *testing.T) {
	p := newExternalProject(t)
	shadow := p.store(t)
	p.write(t, "go.mod", "module x\n\ngo 1.22\n")
	rec := &recordedCommit{}

	if _, err := runGuardSetup(p.code, fakeDeps(true, "y\n", rec)); err != nil {
		t.Fatalf("runGuardSetup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shadow, filepath.FromSlash(guardprofile.RelPath))); err != nil {
		t.Fatalf("profile not in the shadow root: %v", err)
	}
	if rec.repoRoot != shadow {
		t.Fatalf("committed in %s, want the store repo %s", rec.repoRoot, shadow)
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Fatal("guard setup made .wipnote/ in the code repo")
	}
}

func TestEnsureGuardProfile_CodeRootReadsShadowProfile(t *testing.T) {
	p := newExternalProject(t)
	shadow := p.store(t)
	p.write(t, "go.mod", "module x\n\ngo 1.22\n")
	prof := &guardprofile.Profile{Guards: map[string][]guardprofile.Guard{
		guardprofile.PhaseQuality: {{Name: "go-build", Cmd: "go build ./..."}},
	}}
	prof.Approved = guardprofile.Approval{Signature: guardprofile.Signature(prof), By: "x", At: "2026-01-01T00:00:00Z"}
	if err := writeGuardProfile(shadow, prof); err != nil {
		t.Fatal(err)
	}
	rec := &recordedCommit{}

	ensureGuardProfileWith(p.code, fakeDeps(true, "y\n", rec))

	if rec.called {
		t.Fatal("an approved profile in the shadow root was not seen")
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Fatal("guard setup made .wipnote/ in the code repo")
	}
}

// A repo with no store at all gets no profile and no .wipnote/.
func TestEnsureGuardProfile_RepoWithNoStoreWritesNothing(t *testing.T) {
	p := newExternalProject(t)
	p.write(t, "go.mod", "module x\n\ngo 1.22\n")
	rec := &recordedCommit{}

	ensureGuardProfileWith(p.code, fakeDeps(true, "y\n", rec))

	if rec.called {
		t.Fatal("guard setup committed in a repo with no store")
	}
	if _, err := os.Stat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Fatal("guard setup made .wipnote/ in a repo with no store")
	}
}

// Every launcher falls back to the code root when no canonical root resolves.
// What it hands on as the wipnote root must be the shadow root that serves it.
func TestLaunchRoots_CodeRootMapsToShadowRoot(t *testing.T) {
	p := newExternalProject(t)
	shadow := p.store(t)
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "w", wt)

	for name, got := range map[string]string{
		"launchStateRoot code root":   launchStateRoot(p.code, p.code),
		"launchStateRoot unset":       launchStateRoot("", p.code),
		"launchStateRoot worktree":    launchStateRoot("", wt),
		"launchRoot code root":        launchRoot(p.code, wt),
		"launchRoot unset":            launchRoot("", p.code),
		"claudeEnvProjectDir":         claudeEnvProjectDir(LaunchOpts{ProjectRoot: wt, WipnoteRoot: p.code}),
		"launchMarkerRoot":            launchMarkerRoot(LaunchOpts{ProjectRoot: p.code}),
		"codex effectiveProjectDir":   codexLaunchOpts{ProjectRoot: p.code, WipnoteRoot: p.code}.effectiveProjectDir(),
		"codex effectiveProjectDir 2": codexLaunchOpts{ProjectRoot: p.code}.effectiveProjectDir(),
	} {
		if got != shadow {
			t.Errorf("%s = %s, want the shadow root %s", name, got, shadow)
		}
	}
}

// A project with its own in-repo store keeps it as the launch root.
func TestLaunchRoots_InRepoStoreUnchanged(t *testing.T) {
	p := newExternalProject(t)
	if err := createSubdirs(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	if got := launchStateRoot("", p.code); got != p.code {
		t.Fatalf("launchStateRoot = %s, want %s", got, p.code)
	}
	if got := launchRoot(p.code, p.code); got != p.code {
		t.Fatalf("launchRoot = %s, want %s", got, p.code)
	}
}
