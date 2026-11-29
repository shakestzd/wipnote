package hooks

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
)

// bug-46edc37b: a session launched with --work-item held no claim under its
// conversation id, so the work item guard denied every agy file edit.
func TestClaimLaunchWorkItem_OpensClaimUnderConversation(t *testing.T) {
	project := t.TempDir()
	const conv = "11111111-2222-3333-4444-555555555555"
	const target = "note.txt"
	t.Setenv("WIPNOTE_HARNESS", "antigravity")
	t.Setenv(LaunchWorkItemEnv, "feat-aaaa1111")

	if msg := checkYoloWorkItemGuard("Edit", "", false, conv, filepath.Join(project, target), project); msg == "" {
		t.Fatal("the guard must deny before the claim exists")
	}
	ClaimLaunchWorkItem(project, conv)
	if msg := checkYoloWorkItemGuard("Edit", "", false, conv, filepath.Join(project, target), project); msg != "" {
		t.Fatalf("the guard still denies after the launch claim: %s", msg)
	}
	item, ok := canonicalOpenClaim(filepath.Join(project, ".wipnote"), conv)
	if !ok || item != "feat-aaaa1111" {
		t.Fatalf("open claim = %q (ok=%v), want the launch work item", item, ok)
	}

	// A second prompt writes no second row.
	ClaimLaunchWorkItem(project, conv)
	eps, err := claimledger.NewStore(filepath.Join(project, ".wipnote")).ReadShard(conv)
	if err != nil || len(eps) != 1 {
		t.Fatalf("want one claim row, got %d (err=%v)", len(eps), err)
	}
}

// A conversation that released its claim does not get the launch item back.
func TestClaimLaunchWorkItem_SkipsConversationThatClaimedBefore(t *testing.T) {
	project := t.TempDir()
	const conv = "conv-1"
	t.Setenv("WIPNOTE_HARNESS", "antigravity")
	t.Setenv(LaunchWorkItemEnv, "feat-aaaa1111")

	ClaimLaunchWorkItem(project, conv)
	wipnoteDir := filepath.Join(project, ".wipnote")
	if _, err := claimledger.NewStore(wipnoteDir).CloseWorkItem("feat-aaaa1111", claimledger.OutcomeCompleted, time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ClaimLaunchWorkItem(project, conv)
	if item, _ := canonicalOpenClaim(wipnoteDir, conv); item != "" {
		t.Fatalf("the completed launch item was claimed again: %q", item)
	}
}

func TestClaimLaunchWorkItem_OtherHarnessIsLeftAlone(t *testing.T) {
	project := t.TempDir()
	t.Setenv("WIPNOTE_HARNESS", "claude")
	t.Setenv(LaunchWorkItemEnv, "feat-aaaa1111")
	ClaimLaunchWorkItem(project, "s1")
	if item, _ := canonicalOpenClaim(filepath.Join(project, ".wipnote"), "s1"); item != "" {
		t.Fatalf("a Claude session claimed the launch item: %q", item)
	}
}
