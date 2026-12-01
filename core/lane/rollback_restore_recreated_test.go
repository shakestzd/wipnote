package lane_test

// Tests for the eighth-review finding on feat-7e33d2ab (bug-dc806cc5): after
// a checkout during the rollback delete, the create-only restore can fail
// for two reasons. (a) The ref write failed and the ref is really missing:
// the error must print only a create-only repair command, which refuses to
// overwrite a branch. (b) Another process re-created the ref, maybe at
// another commit: the error must not call the ref missing, must print no
// repair command, and must not record a pending restore, so nothing moves
// the re-created ref.

import (
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// repairCommand returns the backquoted git update-ref command in msg, or "".
func repairCommand(msg string) string {
	m := regexp.MustCompile("`(git update-ref [^`]*)`").FindStringSubmatch(msg)
	if m == nil {
		return ""
	}
	return m[1]
}

// wipnote:size-ok: one scenario checked after the rollback and after one retried start; splitting it would repeat the race setup.
func TestLaneBegin_RecreatedRefKeepsItsTipAndGetsNoRepairCommand(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f5f5f5f5", "feat-f6f6f6f6"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	branch, base := res.Item.Branch, res.Item.BaseSHA
	// A commit that is not the base, made without moving any ref.
	newTip := git(t, repo, "commit-tree", base+"^{tree}", "-p", base, "-m", "elsewhere")
	_, restoreCheckout := checkoutBeforeDelete(t, repo, branch)
	defer restoreCheckout()
	var once sync.Once
	defer lane.SetBeforeRestoreForTest(func() {
		once.Do(func() { git(t, repo, "update-ref", "refs/heads/"+branch, newTip, "") })
	})()

	check := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Logf("%s error: %s", what, err)
			if strings.Contains(err.Error(), "update-ref") {
				t.Errorf("%s error prints an update-ref command for a ref another process re-created", what)
			}
			if strings.Contains(strings.ToLower(err.Error()), "missing") {
				t.Errorf("%s error calls the re-created ref missing", what)
			}
		}
		if got := tipOf(t, repo, branch); got != newTip {
			t.Errorf("after the %s, branch %s is at %s; want the re-created tip %s", what, branch, got, newTip)
		}
		if l, rerr := lane.NewStore(store).Read(laneID); rerr == nil && l.Item(item) != nil && l.Item(item).RestorePending {
			t.Errorf("after the %s, the entry records a pending restore for a ref that exists", what)
		}
	}
	rbErr := res.Rollback()
	if rbErr == nil {
		t.Error("rollback that met a re-created ref returned no error")
	}
	check("rollback", rbErr)
	_, err = lane.Open(req, io.Discard)
	check("retried start", err)
}

// gitCmd runs the shell command line in dir with a clean git setup and
// returns its combined output and error.
func gitCmd(dir, line string) (string, error) {
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// wipnote:size-ok: runs the printed command against both ref states; splitting it would repeat the rollback setup.
func TestLaneBegin_MissingRefRepairCommandIsCreateOnly(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f7f7f7f7", "feat-f8f8f8f8"
	res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	branch, base := res.Item.Branch, res.Item.BaseSHA
	_, restoreCheckout := checkoutBeforeDelete(t, repo, branch)
	defer restoreCheckout()
	defer lane.SetRestoreBranchFaultForTest(errors.New("ref write refused"))()

	rbErr := res.Rollback()
	if rbErr == nil {
		t.Fatal("rollback whose ref restore failed returned no error")
	}
	msg := rbErr.Error()
	t.Logf("rollback error: %s", msg)
	want := `git update-ref refs/heads/` + branch + ` ` + base + ` ""`
	got := repairCommand(msg)
	if got != want {
		t.Fatalf("repair command = %q, want the create-only form %q", got, want)
	}
	if !strings.Contains(msg, "refuses to overwrite an existing branch") {
		t.Error("the error does not say the command refuses to overwrite an existing branch")
	}

	// Where the ref exists at another commit, the command fails and leaves it.
	taken := filepath.Join(t.TempDir(), "taken")
	git(t, filepath.Dir(taken), "clone", "-q", repo, taken)
	other := git(t, taken, "commit-tree", base+"^{tree}", "-p", base, "-m", "elsewhere")
	git(t, taken, "update-ref", "refs/heads/"+branch, other)
	if out, err := gitCmd(taken, got); err == nil {
		t.Errorf("the repair command overwrote an existing ref: %s", out)
	}
	if tip := tipOf(t, taken, branch); tip != other {
		t.Errorf("after the repair command, the existing ref is at %s; want it left at %s", tip, other)
	}

	// Where the ref is absent, the command creates it at the base.
	absent := filepath.Join(t.TempDir(), "absent")
	git(t, filepath.Dir(absent), "clone", "-q", repo, absent)
	if out, err := gitCmd(absent, got); err != nil {
		t.Fatalf("the repair command failed where the ref is absent: %v: %s", err, out)
	}
	if tip := tipOf(t, absent, branch); tip != base {
		t.Errorf("the repair command made %s at %s; want the base %s", branch, tip, base)
	}
}
