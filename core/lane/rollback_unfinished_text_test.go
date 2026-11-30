package lane_test

// Test for the seventh-review finding on feat-7e33d2ab (bug-dc806cc5): when
// rollback cannot put a deleted branch ref back, its error must tell the
// owner how to repair it by hand: the full base SHA and the exact
// `git update-ref` command. It must not claim that a retry finishes the
// cleanup: a retry only tries the restore again and stops while it fails.

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneBegin_UnfinishedRollbackErrorNamesRepairCommand(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f3f3f3f3", "feat-f4f4f4f4"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	branch, base := res.Item.Branch, res.Item.BaseSHA
	_, restoreCheckout := checkoutBeforeDelete(t, repo, branch)
	defer restoreCheckout()
	defer lane.SetRestoreBranchFaultForTest(errors.New("ref write refused"))()

	wantCmd := "git update-ref refs/heads/" + branch + " " + base + ` ""`
	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s returned no error", what)
		}
		msg := err.Error()
		t.Logf("%s error: %s", what, msg)
		if !strings.Contains(msg, base) {
			t.Errorf("%s error does not name the full base SHA %s", what, base)
		}
		if !strings.Contains(msg, wantCmd) {
			t.Errorf("%s error does not give the repair command %q", what, wantCmd)
		}
		if strings.Contains(msg, "retries the cleanup") {
			t.Errorf("%s error still promises that a retry finishes the cleanup", what)
		}
	}
	check("rollback", res.Rollback())
	_, err = lane.Open(req, io.Discard)
	check("retried start", err)
}
