package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

func TestReviewDuringBrief(t *testing.T) {
	dir := resumeWorkProject(t)
	writeUsageHandoff(dir, ledgerTestSessionID, 100)
	newest, _ := readHandoffLog(dir)
	tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
	done := make(chan error, 1)
	tx.after = func(step string) error {
		if step == "brief" {
			go func() {
				_, err := claimledger.NewStore(usageStoreDir(dir)).CloseAllForSession("fresh", "fresh", claimledger.OutcomeAbandoned, time.Now())
				done <- err
			}()
			select {
			case err := <-done:
				t.Fatalf("exit overtook receipt: %v", err)
			case <-time.After(150 * time.Millisecond):
			}
		}
		if step == "consumed" {
			wantHeld(t, dir, "fresh", briefItemID)
		}
		return nil
	}
	msg, _, err := tx.run()
	if err != nil || !strings.Contains(msg, briefItemID) {
		t.Fatal(msg, err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("session end stuck")
	}
}

func TestClearAfterConsumptionKeepsSuccessor(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "old", briefItemID, time.Hour)
	writeUsageHandoff(dir, "old", 100)
	startupFrom(t, dir, "fresh", "old")
	askFreshStart(t, dir, "fresh")
	endByClear(t, dir, "fresh", false)
	wantHeld(t, dir, "fresh", briefItemID)
	afterClear(dir, "third")
	wantHeld(t, dir, "third", briefItemID)
	wantHeld(t, dir, "fresh", "")
}

func TestChangedHolderBlocksReceipt(t *testing.T) {
	dir := resumeWorkProject(t)
	writeUsageHandoff(dir, ledgerTestSessionID, 100)
	newest, _ := readHandoffLog(dir)
	tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
	tx.after = func(step string) error {
		if step != "brief" {
			return nil
		}
		path := filepath.Join(usageStoreDir(dir), "claims", "holder-"+briefItemID+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var h map[string]any
		if err := json.Unmarshal(data, &h); err != nil {
			t.Fatal(err)
		}
		h["Version"] = 99
		data, err = json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		return os.WriteFile(path, data, 0600)
	}
	msg, _, err := tx.run()
	_, used := readHandoffLog(dir)
	if err == nil || !strings.Contains(err.Error(), "successor changed") || msg != "" || !used[ledgerTestSessionID].IsZero() {
		t.Fatal(msg, err, used)
	}
}

func recordOtherSession(t *testing.T, dir, other string, ended bool) {
	t.Helper()
	ledger := sessionledger.NewStore(filepath.Join(dir, ".wipnote"))
	if _, err := ledger.Open(sessionledger.Record{SessionID: other, Harness: "claude_code", ProjectDir: ".", StartedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if ended {
		if err := ledger.Close(other, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}
