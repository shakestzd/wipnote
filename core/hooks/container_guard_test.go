package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
)

// A container worker that started its item may write code. Once the host
// refuses that claim the guard blocks the write and says why.
func TestWriteGuardFollowsWorkerClaim(t *testing.T) {
	dir := claimProject(t, briefItemID)
	const run = "dlg-0123456789ab"
	runDir := filepath.Join(dir, ".wipnote", "delegate", "runs", run)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s := claimledger.NewStore(filepath.Join(dir, ".wipnote"))
	t.Setenv(containerwrite.RunEnv, run)
	guard := func() string {
		t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
		defer t.Setenv(containerwrite.PlaceEnv, "")
		return checkYoloWorkItemGuard("Write", "", true, "w", filepath.Join(dir, "x.go"), dir)
	}
	if guard() == "" {
		t.Fatal("write allowed before any claim")
	}
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	if _, _, err := s.Open("w", claimledger.Episode{SessionID: "w", AgentID: "__root__", WorkItemID: briefItemID}); err != nil {
		t.Fatal(err)
	}
	if got := canonicalFamilyActiveWorkItem(dir, "w"); got != briefItemID {
		t.Errorf("active item %q", got)
	}
	if got := guard(); got != "" {
		t.Fatalf("write denied after the worker's own start: %s", got)
	}
	if _, _, err := s.Open("host", claimledger.Episode{SessionID: "host", AgentID: "__root__", WorkItemID: briefItemID}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.FoldProposals(runDir, claimledger.Sharing{}); err == nil {
		t.Fatal("stale claim folded")
	}
	if got := guard(); !strings.Contains(got, "refused") || !strings.Contains(got, briefItemID) {
		t.Fatalf("refusal not explained: %q", got)
	}
}
