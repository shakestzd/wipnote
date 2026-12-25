package hooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stop_hotpath_test.go — feat-c08d1ba1 slice-6.
//
// Proves the Stop hook's ~5.45s uncontended baseline is gone: the per-item git
// auto-commit of done-but-uncommitted artifacts (reconcileDoneButUncommitted,
// profiled at ~7.2s for 200 dirty done-features) was moved OFF the Stop hot path
// onto the serve-side drain (ReconcileDoneButUncommittedForProject). These tests
// assert two things:
//
//  1. NOT-ON-HOT-PATH: Stop leaves dirty done artifacts UNCOMMITTED (it must not
//     fork git per item).
//  2. DEFERRED WORK COMPLETES: the serve-drain entry point
//     ReconcileDoneButUncommittedForProject still auto-commits them, so nothing
//     is silently dropped.

// seedDirtyDoneFeatures inserts n done features into the DB and writes their
// on-disk .wipnote/<type>s/<id>.html artifacts uncommitted, so the OLD Stop path
// would fork git status/add/diff/commit once per item. Returns the project root
// (a real git repo) and the session ID Stop will resolve.
func seedDirtyDoneFeatures(t *testing.T, td *testDB, n int) (projectDir, sessionID string) {
	t.Helper()
	root := t.TempDir()
	gitInitRepo(t, root)
	if err := os.MkdirAll(filepath.Join(root, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("feat-%08d", i)
		td.addFeature(id, "feature", "done item", "done")
		writeArtifact(t, root, "feature", id)
	}
	// Stop resolves the session via the event's SessionID; setupTestDB seeds
	// "test-sess", so reuse it as the live session for the Stop call.
	return root, "test-sess"
}

func dirtyArtifactPaths(t *testing.T, root string, n int) []string {
	t.Helper()
	paths := make([]string, n)
	for i := 0; i < n; i++ {
		paths[i] = filepath.Join(root, ".wipnote", "features", fmt.Sprintf("feat-%08d.html", i))
	}
	return paths
}

func countDirty(t *testing.T, root string, paths []string) int {
	t.Helper()
	dirty := 0
	for _, p := range paths {
		out, _ := exec.Command("git", "-C", root, "status", "--porcelain", "--", p).CombinedOutput()
		if strings.TrimSpace(string(out)) != "" {
			dirty++
		}
	}
	return dirty
}

// TestStop_DoesNotCommitDoneArtifacts_OnHotPath proves the cost was REMOVED, not
// merely fast: after Stop, the dirty done-feature artifacts are still
// uncommitted, because Stop no longer runs reconcileDoneButUncommitted.
func TestStop_DoesNotCommitDoneArtifacts_OnHotPath(t *testing.T) {
	clearNestedEnv(t)
	td := setupTestDB(t)

	const nDone = 5
	projectDir, sessionID := seedDirtyDoneFeatures(t, td, nDone)
	paths := dirtyArtifactPaths(t, projectDir, nDone)

	if got := countDirty(t, projectDir, paths); got != nDone {
		t.Fatalf("precondition: expected %d dirty artifacts, got %d", nDone, got)
	}

	event := &CloudEvent{SessionID: sessionID, CWD: projectDir, LastAssistantMessage: "done"}
	if _, err := Stop(event); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Hot path must NOT have committed them (that work is deferred to serve).
	if got := countDirty(t, projectDir, paths); got != nDone {
		t.Fatalf("Stop auto-committed %d/%d done artifacts on the hot path; the per-item "+
			"git loop must be deferred to the serve drain, not run on Stop",
			nDone-got, nDone)
	}
}

// TestReconcileDrain_DeferredAutoCommit_Completes proves the deferred work is not
// silently dropped: the serve-drain entry point ReconcileDoneButUncommittedForProject
// auto-commits the same dirty done-feature artifacts the Stop hot path skipped.
func TestReconcileDrain_DeferredAutoCommit_Completes(t *testing.T) {
	clearNestedEnv(t)
	td := setupTestDB(t)

	const nDone = 5
	projectDir, _ := seedDirtyDoneFeatures(t, td, nDone)
	paths := dirtyArtifactPaths(t, projectDir, nDone)

	if got := countDirty(t, projectDir, paths); got != nDone {
		t.Fatalf("precondition: expected %d dirty artifacts, got %d", nDone, got)
	}

	// The serve-side drain performs the deterministic auto-commit off the hot path.
	committed := ReconcileDoneButUncommittedForProject(projectDir)
	if len(committed) != nDone {
		t.Fatalf("deferred drain committed %d items, expected %d: %v", len(committed), nDone, committed)
	}

	// Every artifact must now be committed (working tree clean for each path).
	if got := countDirty(t, projectDir, paths); got != 0 {
		t.Fatalf("deferred drain left %d/%d artifacts uncommitted — deferred work was dropped",
			got, nDone)
	}

	// Idempotent: a second drain commits nothing (no wedge, no HEAD churn).
	if again := ReconcileDoneButUncommittedForProject(projectDir); len(again) != 0 {
		t.Fatalf("second deferred drain re-committed %v; must be a no-op", again)
	}
}
