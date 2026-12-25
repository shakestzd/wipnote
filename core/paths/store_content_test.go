package paths_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// writeUnder makes each entry under dir/.wipnote: a name ending in / is a
// folder, any other name a file.
func writeUnder(t *testing.T, dir string, entries ...string) {
	t.Helper()
	store := filepath.Join(dir, ".wipnote")
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		p := filepath.Join(store, e)
		if e[len(e)-1] == '/' {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Folders a launch or a running session leaves in a repo that has no store of
// its own (bug-3b6dcfb8): none of them is a store.
var strayLayouts = map[string][]string{
	"guard profile only": {"guard-profile.yaml"},
	"runtime files only": {"logs/", "sessions/", "otel-collector.lease.pid", "otel-collector.lock", ".gitignore"},
	"empty folder":       {},
}

func TestStoreContent_StrayRepoFolderDoesNotHideShadow(t *testing.T) {
	for name, layout := range strayLayouts {
		t.Run(name, func(t *testing.T) {
			repo := newRepo(t, filepath.Join(externalEnv(t), "repo"))
			shadow := createStore(t, repo)
			writeUnder(t, repo, layout...)
			if paths.HasStore(repo) {
				t.Fatal("HasStore is true for a stray folder")
			}
			if got := resolveAt(t, repo); got != shadow {
				t.Fatalf("ResolveProjectDir = %s, want the shadow root %s", got, shadow)
			}
			if got := paths.StoreOwnerFor(repo); got != shadow {
				t.Fatalf("StoreOwnerFor = %s, want %s", got, shadow)
			}
			if got := paths.ExternalStoreFor(repo); got != shadow {
				t.Fatalf("ExternalStoreFor = %s, want %s", got, shadow)
			}
			if owner, code := paths.Roots(repo); owner != shadow || code != repo {
				t.Fatalf("Roots = (%s, %s), want (%s, %s)", owner, code, shadow, repo)
			}
			if paths.IsStoreOwner(repo) {
				t.Fatal("IsStoreOwner is true for a stray folder")
			}
			sub := filepath.Join(repo, "pkg")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			if got := resolveAt(t, sub); got != shadow {
				t.Fatalf("from a subfolder: %s, want %s", got, shadow)
			}
		})
	}
}

// A committed guard profile is checked out in every worktree; each one used to
// get its own empty store.
func TestStoreContent_WorktreeWithStrayFolderSharesShadow(t *testing.T) {
	base := externalEnv(t)
	repo := newRepo(t, filepath.Join(base, "repo"))
	shadow := createStore(t, repo)
	writeUnder(t, repo, "guard-profile.yaml")
	mustGit(t, repo, "add", ".wipnote/guard-profile.yaml")
	mustGit(t, repo, "commit", "-q", "-m", "profile")
	wt := filepath.Join(base, "wt")
	mustGit(t, repo, "worktree", "add", "-q", "-b", "w", wt)
	if _, err := os.Stat(filepath.Join(wt, ".wipnote", "guard-profile.yaml")); err != nil {
		t.Fatalf("worktree lacks the checked-out profile: %v", err)
	}
	if got := resolveAt(t, wt); got != shadow {
		t.Fatalf("worktree resolves to %s, want %s", got, shadow)
	}
	if got := paths.ResolveViaGitCommonDir(wt); got != shadow {
		t.Fatalf("ResolveViaGitCommonDir = %s, want %s", got, shadow)
	}
	if got := paths.StoreOwnerFor(wt); got != shadow {
		t.Fatalf("StoreOwnerFor = %s, want %s", got, shadow)
	}
}

// What `wipnote init --in-repo` makes still wins over a shadow root, and so
// does a clone of it, where git dropped the empty item folders.
func TestStoreContent_RealInRepoStoreStillWins(t *testing.T) {
	layouts := map[string][]string{
		"fresh init":         {"features/", "bugs/", "spikes/", "tracks/", "sessions/", "styles.css"},
		"clone with no item": {"styles.css", ".gitignore"},
		"items only":         {"bugs/", "guard-profile.yaml"},
		"plans only":         {"plans/"},
	}
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			repo := newRepo(t, filepath.Join(externalEnv(t), "repo"))
			createStore(t, repo)
			writeUnder(t, repo, layout...)
			if !paths.HasStore(repo) {
				t.Fatal("HasStore is false for a real in-repo store")
			}
			if got := resolveAt(t, repo); got != repo {
				t.Fatalf("ResolveProjectDir = %s, want the in-repo store %s", got, repo)
			}
			if got := paths.StoreOwnerFor(repo); got != repo {
				t.Fatalf("StoreOwnerFor = %s, want %s", got, repo)
			}
			if !paths.StoreCreationAllowed(repo) {
				t.Fatal("StoreCreationAllowed is false in a repo with a real store")
			}
		})
	}
}

// Writers ask StoreCreationAllowed before they make .wipnote/; a stray folder
// must not open the door for them.
func TestStoreContent_StrayFolderDoesNotAllowWriters(t *testing.T) {
	for name, layout := range strayLayouts {
		t.Run(name, func(t *testing.T) {
			repo := newRepo(t, filepath.Join(externalEnv(t), "repo"))
			writeUnder(t, repo, layout...)
			if paths.StoreCreationAllowed(repo) {
				t.Fatal("StoreCreationAllowed is true in a repo whose .wipnote/ is not a store")
			}
		})
	}
}

// A shadow root is a store by where it is, whatever it holds yet.
func TestStoreContent_ShadowRootIsAStore(t *testing.T) {
	repo := newRepo(t, filepath.Join(externalEnv(t), "repo"))
	shadow := createStore(t, repo)
	if !paths.HasStore(shadow) {
		t.Fatal("HasStore is false for a shadow root")
	}
	if !paths.IsStoreOwner(shadow) {
		t.Fatal("IsStoreOwner is false for a shadow root")
	}
}

// A repo whose only .wipnote/ is stray is not wipnote-aware: its project dir
// normalizes as a repo with no folder at all does.
func TestStoreContent_StrayFolderDoesNotAnchorNormalize(t *testing.T) {
	base := externalEnv(t)
	bare := newRepo(t, filepath.Join(base, "bare"))
	stray := newRepo(t, filepath.Join(base, "stray"))
	writeUnder(t, stray, "logs/", "sessions/")
	// What an unanchored path becomes depends on where the temp folder is: only a
	// path HostPathPattern matches gets "unresolved:", and /tmp is not one. So
	// compare the two repos instead of naming the value.
	bareGot := paths.NormalizeProjectDir(bare)
	if bareGot == "." {
		t.Fatal("repo with no store normalizes to \".\", so it was anchored")
	}
	want := strings.Replace(bareGot, bare, stray, 1)
	if got := paths.NormalizeProjectDir(stray); got != want {
		t.Fatalf("NormalizeProjectDir = %q, want %q as for a repo with no .wipnote/", got, want)
	}
}
