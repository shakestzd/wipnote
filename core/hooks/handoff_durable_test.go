package hooks

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/fsprobe"
)

// A receipt must not outlive the brief or the holder it stands for, so each is
// on disk before the next step.
func TestSwitchSyncsEachStep(t *testing.T) {
	dir := resumeWorkProject(t)
	writeUsageHandoff(dir, ledgerTestSessionID, 100)
	newest, _ := readHandoffLog(dir)
	var synced []string
	fsprobe.Set(func(op fsprobe.Op, path string) {
		if op == fsprobe.OpSync {
			synced = append(synced, path)
		}
	})
	defer fsprobe.Set(nil)
	brief, _ := sessionFilePath(dir, ledgerTestSessionID, usageHandoffFile)
	want := map[string]string{
		"holder":   filepath.Join(usageStoreDir(dir), claimledger.DirName),
		"brief":    filepath.Dir(brief),
		"consumed": handoffsLog(dir),
	}
	tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
	tx.after = func(step string) error {
		if path := want[step]; path != "" && !slices.Contains(synced, path) {
			t.Errorf("%s returned before %s was synced", step, filepath.Base(path))
		}
		return nil
	}
	if _, _, err := tx.run(); err != nil {
		t.Fatal(err)
	}
}
