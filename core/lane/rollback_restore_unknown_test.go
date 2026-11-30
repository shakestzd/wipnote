package lane_test

// Test for the eighth-review finding on feat-7e33d2ab (bug-dc806cc5): when
// the create-only restore fails and git cannot say whether the ref exists
// now, the state is unknown. The entry stays marked as rolling back, with
// the restore still pending, and no error prints a command that could
// overwrite a branch, on the rollback or on a retried start.

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneBegin_UnknownRefStateKeepsEntryMarkedWithNoCommand(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f9f9f9f9", "feat-fafafafa"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	_, restoreCheckout := checkoutBeforeDelete(t, repo, res.Item.Branch)
	defer restoreCheckout()
	defer lane.SetRestoreBranchFaultForTest(errors.New("ref write refused"))()
	defer lane.SetBranchStateFaultForTest(errors.New("ref query refused"))()

	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s with an unknown ref state returned no error", what)
		}
		t.Logf("%s error: %s", what, err)
		if strings.Contains(err.Error(), "update-ref") {
			t.Errorf("%s error prints an update-ref command although the ref state is unknown", what)
		}
		if e := readEntry(t, store, laneID, item); !e.RollingBack || !e.RestorePending {
			t.Errorf("after the %s, entry rolling back = %v, restore pending = %v; want both true",
				what, e.RollingBack, e.RestorePending)
		}
	}
	check("rollback", res.Rollback())
	_, err = lane.Open(req, io.Discard)
	check("retried start", err)
}
