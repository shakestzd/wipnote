package claimledger

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

const claimRun = "dlg-0123456789ab"

// claimProject is a temp .wipnote with a run folder and one host shard
// holding the host orchestrator's open episode on feat-x.
func claimProject(t *testing.T) (wipnoteDir, runDir string, hostShard []byte) {
	t.Helper()
	wipnoteDir = filepath.Join(t.TempDir(), ".wipnote")
	runDir = filepath.Join(wipnoteDir, "delegate", "runs", claimRun)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	t.Setenv(containerwrite.RunEnv, claimRun)
	host := NewStore(wipnoteDir)
	mustOpen(t, host, "host-root", "host-root", "claude", "feat-x", time.Now().UTC().Add(-time.Hour))
	data, err := os.ReadFile(host.ShardPath("host-root"))
	if err != nil {
		t.Fatal(err)
	}
	return wipnoteDir, runDir, data
}

// inWorker runs fn as the container worker of claimRun.
func inWorker(t *testing.T, fn func()) {
	t.Helper()
	t.Setenv(containerwrite.RunEnv, claimRun)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	defer t.Setenv(containerwrite.PlaceEnv, "")
	fn()
}

// TestContainerWorker_ClaimsWriteOnlyOwnFiles: inside a container worker
// every claim write (open, close, close-all, close-work-item) goes to the
// worker's own files in its run folder; no shared shard is written, not even
// the host's shard that a completion would close. The worker's own reads see
// its episodes and the host's. A completion that would close a host shard
// leaves an op for the host fold.
func TestContainerWorker_ClaimsWriteOnlyOwnFiles(t *testing.T) {
	wipnoteDir, runDir, hostBefore := claimProject(t)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	w := NewStore(wipnoteDir)
	now := time.Now().UTC()
	mustOpen(t, w, "w-root", "w-root", "claude", "feat-x", now)
	mustOpen(t, w, "w-root", "w-root", "claude", "feat-y", now)
	if _, err := w.Close("w-root", "w-root", "claude", "feat-y", OutcomeReleased, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.CloseAllForSession("w-root", "w-root", OutcomeAbandoned, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, w, "w-root", "w-root", "claude", "feat-x", now.Add(3*time.Minute))
	n, err := w.CloseWorkItem("feat-x", OutcomeCompleted, now.Add(4*time.Minute), now.Add(4*time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("CloseWorkItem = %d, %v; want the worker's own one closed here", n, err)
	}
	shared := filepath.Join(wipnoteDir, DirName)
	if after, _ := os.ReadFile(filepath.Join(shared, "sess-host-root.html")); string(after) != string(hostBefore) {
		t.Error("the container worker rewrote the host's shard")
	}
	if _, err := os.Stat(filepath.Join(shared, "sess-w-root.html")); !os.IsNotExist(err) {
		t.Errorf("the container worker wrote a shared shard (err %v)", err)
	}
	own, _ := readRows(filepath.Join(runDir, DirName, "sess-w-root.html"))
	if len(own) != 3 {
		t.Errorf("own shard holds %d episodes, want 3", len(own))
	}
	ops, _ := ReadPendingCloses(runDir)
	if len(ops) != 1 || ops[0].WorkItemID != "feat-x" || ops[0].Outcome != OutcomeCompleted {
		t.Errorf("pending closes %+v, want one for feat-x", ops)
	}
	all, _ := w.ReadAll()
	var mine, hosts int
	for _, e := range all {
		switch e.RootSessionID {
		case "w-root":
			mine++
		case "host-root":
			hosts++
		}
	}
	if mine != 3 || hosts != 1 {
		t.Errorf("worker's ReadAll: %d own, %d host episodes; want 3 and 1", mine, hosts)
	}
	if _, err := w.Reconcile(func(string) bool { return false }, now); !errors.Is(err, ErrContainerWorker) {
		t.Errorf("Reconcile inside a worker: %v, want ErrContainerWorker", err)
	}
}

// TestHost_ClaimsStillWriteSharedShards is the other side: on the host the
// same writes go to the shared shards and leave no own files.
func TestHost_ClaimsStillWriteSharedShards(t *testing.T) {
	wipnoteDir, runDir, _ := claimProject(t)
	s := NewStore(wipnoteDir)
	mustOpen(t, s, "h2", "h2", "claude", "feat-x", time.Now().UTC())
	if n, err := s.CloseWorkItem("feat-x", OutcomeCompleted, time.Now().UTC(), time.Time{}); err != nil || n != 2 {
		t.Fatalf("CloseWorkItem = %d, %v; want both shared episodes", n, err)
	}
	if _, err := os.Stat(filepath.Join(runDir, DirName)); !os.IsNotExist(err) {
		t.Errorf("the host wrote own claim files (err %v)", err)
	}
}

// TestFoldProposals_AppliesOnceBesideHostRows: the fold adds the worker's
// episode and its end to the root's shared shard, keeps an episode the host
// appended there in between, and is a no-op the second time.
func TestFoldProposals_AppliesOnceBesideHostRows(t *testing.T) {
	wipnoteDir, runDir, _ := claimProject(t)
	now := time.Now().UTC()
	s := NewStore(wipnoteDir)
	inWorker(t, func() {
		mustOpen(t, s, "w-root", "w-root", "claude", "feat-w", now)
		if _, err := s.Close("w-root", "w-root", "claude", "feat-w", OutcomeReleased, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	})
	mustOpen(t, s, "w-root", "w-root", "codex", "feat-z", now) // the host wrote this root's shard too
	if n, _, err := s.FoldProposals(runDir, Sharing{}); err != nil || n != 1 {
		t.Fatalf("fold = %d, %v; want one episode added", n, err)
	}
	if got, _ := s.ReadShard("w-root"); len(got) != 2 {
		t.Fatalf("shared shard %+v: want the host's and the worker's episode", got)
	}
	before, _ := os.ReadFile(s.ShardPath("w-root"))
	if n, _, err := s.FoldProposals(runDir, Sharing{}); n != 0 || err != nil {
		t.Errorf("second fold changed %d, %v", n, err)
	}
	if after, _ := os.ReadFile(s.ShardPath("w-root")); string(after) != string(before) {
		t.Error("second fold rewrote the shard")
	}
	inWorker(t, func() {
		if _, _, err := s.FoldProposals(runDir, Sharing{}); !errors.Is(err, ErrContainerWorker) {
			t.Errorf("fold inside a worker: %v, want ErrContainerWorker", err)
		}
	})
}

// ReadPendingCloses reads the pending closes in a worker's run folder.
func ReadPendingCloses(runDir string) ([]PendingClose, error) {
	var out []PendingClose
	hs, err := holdersIn(filepath.Join(runDir, DirName))
	for _, h := range hs {
		if h.Proposal != nil {
			out = append(out, h.Proposal.Closes...)
		}
	}
	return out, err
}
