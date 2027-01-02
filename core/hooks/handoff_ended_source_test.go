package hooks

import (
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
)

// A source can end after the switch picked its time and before the switch
// reads the claims. Its end is then older than the switch, so nothing moves.
func TestSourceEndedJustBeforeSwitch(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "old", briefItemID, time.Hour)
	writeUsageHandoff(dir, "old", 100)
	newest, _ := readHandoffLog(dir)
	now := time.Now()
	tx := ownershipSwitch{dir: dir, rec: newest["old"], to: "fresh", named: true, now: now}
	tx.after = func(step string) error {
		if step != "intent" {
			return nil
		}
		_, err := claimledger.NewStore(usageStoreDir(dir)).CloseAllForSession("old", "old", claimledger.OutcomeAbandoned, now.Add(-time.Millisecond))
		return err
	}
	msg, _, err := tx.run()
	if err != nil {
		t.Fatal(err)
	}
	wantHeld(t, dir, "fresh", "")
	for _, want := range []string{"old", briefItemID, "no owner", "wipnote feature start " + briefItemID} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q misses %q", msg, want)
		}
	}
}

// Only work that is still free and in progress is worth naming.
func TestEndedSourceNamesOnlyFreeWork(t *testing.T) {
	const held, done = "feat-aaaa0001", "feat-aaaa0002"
	dir := claimProject(t, held, done)
	holdRoot(t, dir, "old", held, time.Hour)
	holdRoot(t, dir, "old", done, time.Hour)
	writeUsageHandoff(dir, "old", 100)
	endByClear(t, dir, "old", false)
	holdRoot(t, dir, "other", held, time.Minute)
	setClaimItemStatus(t, dir, done, "done")
	if got := startupFrom(t, dir, "fresh", "old"); strings.Contains(got, "no owner") {
		t.Fatalf("named work that is held or done: %q", got)
	}
}
