package container

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/gateledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// staleClaim has the worker propose item, then a host session take it.
func staleClaim(t *testing.T, dir, item string) {
	t.Helper()
	s := claimledger.NewStore(dir)
	t.Setenv(containerwrite.RunEnv, foldRun)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	if _, _, err := s.Open("w", claimledger.Episode{SessionID: "w", AgentID: "root", WorkItemID: item}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	if _, _, err := s.Open("h", claimledger.Episode{SessionID: "h", AgentID: "root", WorkItemID: item}); err != nil {
		t.Fatal(err)
	}
}

// A refused claim keeps nothing else off the host. The folder stays unfolded
// while it holds the only copy of that claim, and settles once the run ended
// and the host recorded it, so a sweep can remove it.
func TestFold_RefusedClaimStillFoldsGates(t *testing.T) {
	dir, run := foldProject(t)
	workerWrites(t, dir, "ffffffff-1111-2222-3333-444444444444", time.Now().Add(-2*time.Hour))
	staleClaim(t, dir, "item")
	clock := time.Now().Add(time.Hour)
	foldNow = func() time.Time { return clock }
	t.Cleanup(func() { foldNow = time.Now })
	n, err := FoldPending(dir)
	if err == nil || !strings.Contains(err.Error(), "item") || !strings.Contains(err.Error(), foldRun) {
		t.Errorf("refusal without its run and item: %v", err)
	}
	if gates, _ := gateledger.NewStore(dir).ReadAll(); len(gates) != 1 {
		t.Errorf("%d gate rows on the host, want 1", len(gates))
	}
	if !Unfolded(run) {
		t.Error("a folder with an unrecorded claim counts as folded")
	}
	if err := os.WriteFile(filepath.Join(run, runstore.FileExit), []byte("0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, _ = FoldPending(dir)
	if n != 1 || Unfolded(run) {
		t.Errorf("a settled folder is still unfolded (folded %d)", n)
	}
	// The refusal stands until the worker proposes again, so a caller whose
	// fold comes second still hears of it.
	if _, err := Fold(dir, run); err == nil {
		t.Error("a second fold hid the refusal")
	}
}

// Every run's report survives, not only the first one's.
func TestReport_PrintsEveryFoldError(t *testing.T) {
	dir, _ := foldProject(t)
	staleClaim(t, dir, "one")
	staleClaim(t, dir, "two")
	_, err := FoldPending(dir)
	var out bytes.Buffer
	Report(&out, err)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "one") || !strings.Contains(lines[1], "two") {
		t.Fatalf("report %q", out.String())
	}
	Report(&out, nil)
	if got := strings.Count(out.String(), "\n"); got != 2 {
		t.Errorf("a clean fold printed: %q", out.String())
	}
}
