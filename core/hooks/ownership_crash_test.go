package hooks

import (
	"errors"
	"github.com/shakestzd/wipnote/core/claimledger"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSwitchProcessExit(t *testing.T) {
	if dir := os.Getenv("TEST_SWITCH_PROJECT"); dir != "" {
		newest, _ := readHandoffLog(dir)
		tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
		tx.after = func(step string) error {
			if step == os.Getenv("TEST_SWITCH_EXIT") {
				os.Exit(79)
			}
			return nil
		}
		_, _, err := tx.run()
		t.Fatalf("did not stop at write: %v", err)
	}
	for _, gap := range []string{"intent", "queue", "workers", "family", "state", "holder", "open", "release", "brief", "consumed"} {
		t.Run(gap, func(t *testing.T) {
			dir := resumeWorkProject(t)
			writeUsageHandoff(dir, ledgerTestSessionID, 100)
			cmd := exec.Command(os.Args[0], "-test.run=^TestSwitchProcessExit$")
			cmd.Env = append(os.Environ(), "TEST_SWITCH_PROJECT="+dir, "TEST_SWITCH_EXIT="+gap)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 79 {
				t.Fatalf("child %v %s", err, out)
			}
			if _, err := SessionStart(&CloudEvent{SessionID: "fresh", Source: "resume"}, dir); err != nil {
				t.Fatal(err)
			}
			checkOwnership(t, dir)
			checkSwitchIDs(t, dir)
		})
	}
}

func TestHolderExitBeforeFirstAudit(t *testing.T) {
	dir := interruptedMove(t, "holder")
	closeClaimEpisodesCheap(dir, "fresh", claimledger.OutcomeAbandoned, time.Now())
	wantHeld(t, dir, "fresh", "")
	recoverMove(t, dir)
}
