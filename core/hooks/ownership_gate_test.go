package hooks

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
)

func TestForeignOwnerAtOpen(t *testing.T) {
	for _, kind := range []string{"restore", "start", "transfer", "launcher", "fold", "switch"} {
		t.Run(kind, func(t *testing.T) {
			dir := claimProject(t, briefItemID)
			s := claimledger.NewStore(usageStoreDir(dir))
			e := claimledger.Episode{ID: "episode", AgentID: "__root__", SessionID: "fresh", RootSessionID: "fresh", WorkItemID: briefItemID, StartedAt: time.Now()}
			if kind == "transfer" || kind == "switch" {
				holdRoot(t, dir, "old", briefItemID, time.Hour)
			}
			h := planClaimHandover(dir, "fresh", handoffRecord{Session: "old"}, true)
			if kind != "switch" {
				holdRoot(t, dir, "foreign", briefItemID, 0)
			}
			switch kind {
			case "restore":
				if opened, err := s.Restore(e); err != nil || opened {
					t.Fatalf("restore %v %v", opened, err)
				}
			case "start":
				if _, _, err := s.Open("fresh", e); err != claimledger.ErrHeld {
					t.Fatalf("start %v", err)
				}
			case "transfer":
				if said := h.move(); said != "" {
					t.Fatal(said)
				}
			case "launcher":
				t.Setenv("WIPNOTE_HARNESS", "antigravity")
				t.Setenv(LaunchWorkItemEnv, briefItemID)
				t.Setenv(LaunchSessionEnv, "launcher")
				ClaimLaunchWorkItem(dir, "fresh")
			case "fold":
				if n, err := s.MergeOwnShard(filepath.Base(s.ShardPath("fresh")), []claimledger.Episode{e}); n != 0 || err != nil {
					t.Fatalf("fold %d %v", n, err)
				}
			case "switch":
				checkSkippedAssignment(t, dir)
			}
			wantHeld(t, dir, "foreign", briefItemID)
			if openIn(t, dir, "fresh") != 0 {
				t.Fatal("opened alongside foreign owner")
			}
		})
	}
}

func checkSkippedAssignment(t *testing.T, dir string) {
	writeUsageHandoff(dir, "old", 100)
	newest, _ := readHandoffLog(dir)
	tx := ownershipSwitch{dir: dir, rec: newest["old"], to: "fresh", named: true, now: time.Now()}
	tx.after = func(step string) error {
		if step == "state" {
			holdRoot(t, dir, "foreign", briefItemID, 0)
		}
		return nil
	}
	_, body, err := tx.run()
	if err != nil || body == "" || strings.Contains(body, "your current assignment") {
		t.Fatalf("skipped assignment: %v %s", err, body)
	}
}

func TestMissingItemCommand(t *testing.T) {
	got := missingActions([]resumeItem{{ID: briefItemID, Claimed: true}}, "", "old", time.Time{})
	if !strings.Contains(strings.Join(got, " "), "wipnote context-pack "+briefItemID) {
		t.Fatal(got)
	}
}

func TestLaunchSharesOnlyWithLauncher(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "launcher", briefItemID, time.Minute)
	t.Setenv("WIPNOTE_HARNESS", "antigravity")
	t.Setenv(LaunchSessionEnv, "launcher")
	t.Setenv(LaunchWorkItemEnv, briefItemID)
	ClaimLaunchWorkItem(dir, "fresh")
	if openIn(t, dir, "fresh") != 1 {
		t.Fatal("launcher sharing refused")
	}
}
