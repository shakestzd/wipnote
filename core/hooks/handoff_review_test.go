package hooks

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/fsprobe"
)

func storeBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(filepath.Join(dir, ".wipnote"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		files[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestReviewDebugReadOnly(t *testing.T) {
	dir := claimProject(t)
	t.Setenv("WIPNOTE_DEBUG", "1")
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	ev := thresholdEvent(t, dir)
	before := storeBytes(t, dir)
	msg := checkThreshold(ev, dir, ledgerTestSessionID).missing
	if !strings.Contains(msg, "Repair") || !strings.Contains(msg, "active item") {
		t.Error(msg)
	}
	if after := storeBytes(t, dir); !maps.Equal(before, after) {
		t.Fatal(changed(before, after))
	}
}

func TestReviewSharedHistory(t *testing.T) {
	dir := claimProject(t, briefItemID, "feat-other")
	putResumeNotes(t, dir, briefItemID)
	html := briefItemHTML("feat-other", "First", nil, "", briefQuestions)
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", "feat-other.html"), []byte(html), 0644); err != nil {
		t.Fatal(err)
	}
	holdRoot(t, dir, ledgerTestSessionID, "feat-other", time.Hour)
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	holdRoot(t, dir, "worker", "feat-other", 0)
	r := thresholdStop(t, thresholdEvent(t, dir))
	for _, want := range []string{"wipnote note feat-other", "Which cap do we use?", "Ask the owner"} {
		if r.Decision != "block" || !strings.Contains(r.Reason, want) {
			t.Errorf("missing %s in %+v", want, r)
		}
	}
}

func TestReviewTransferRechecks(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "source", briefItemID, time.Minute)
	h := planClaimHandover(dir, "next", handoffRecord{Session: "source"}, true)
	if len(h.claims) != 1 {
		t.Fatal(h.claims)
	}
	holdRoot(t, dir, "other", briefItemID, 0)
	if got := h.move(); got != "" {
		t.Error(got)
	}
	wantHeld(t, dir, "next", "")
	wantHeld(t, dir, "source", briefItemID)
}

func TestReviewRestoreBatch(t *testing.T) {
	dir := claimProject(t, briefItemID, "feat-other")
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Hour)
	holdRoot(t, dir, ledgerTestSessionID, "feat-other", time.Minute)
	if _, err := SessionEnd(resumeEvent(dir), dir); err != nil {
		t.Fatal(err)
	}
	holdRoot(t, dir, "other", "feat-unrelated", 0)
	path := claimledger.NewStore(filepath.Join(dir, ".wipnote")).ShardPath("other")
	reads := 0
	fsprobe.Set(func(op fsprobe.Op, p string) {
		if op == fsprobe.OpRead && p == path {
			reads++
		}
	})
	defer fsprobe.Set(nil)
	resumeClaims(dir, ledgerTestSessionID)
	if reads != 0 || openIn(t, dir, ledgerTestSessionID) != 2 {
		t.Fatalf("read unrelated shard %d times, want no shard reads for ownership", reads)
	}

}

func TestReviewFreshAfterRun(t *testing.T) {
	dir := claimProject(t, briefItemID)
	putResumeNotes(t, dir, briefItemID)
	ev := thresholdEvent(t, dir)
	if r := thresholdStop(t, ev); !strings.Contains(r.SystemMessage, "Handoff saved") {
		t.Fatal(r)
	}
	launch := backgroundBash(dir, "toolu_C", "still-running", "build")
	launch.SessionID = ledgerTestSessionID
	PostToolUseRecord(launch)
	before := storeBytes(t, dir)
	now := time.Now()
	for _, st := range []ColdStatus{
		FreshStartHandoff(dir, ledgerTestSessionID, ev.TranscriptPath, now),
		ManualFreshStart(dir, ledgerTestSessionID, ev.TranscriptPath, now, false),
	} {
		if st.Handoff != "" {
			t.Errorf("allowed switch %+v", st)
		}
	}
	if !maps.Equal(before, storeBytes(t, dir)) {
		t.Error("changed the saved handoff")
	}
}

func TestHolderReadinessAndMoveIgnoreUnrelatedAudit(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "old", briefItemID, time.Minute)
	holdRoot(t, dir, "unrelated", "other", time.Hour)
	path := claimledger.NewStore(usageStoreDir(dir)).ShardPath("unrelated")
	reads := 0
	fsprobe.Set(func(op fsprobe.Op, p string) {
		if op == fsprobe.OpRead && p == path {
			reads++
		}
	})
	defer fsprobe.Set(nil)
	check := checkHandoff(dir, "old", 100)
	if check.item != briefItemID {
		t.Fatal(check.item)
	}
	writeUsageHandoff(dir, "old", 100)
	startupFrom(t, dir, "fresh", "old")
	wantHeld(t, dir, "fresh", briefItemID)
	if reads != 0 {
		t.Fatalf("read unrelated session history %d times", reads)
	}
}
