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
			holdRoot(t, dir, "old", briefItemID, time.Hour)
			defer monitorOwner(t, s)()
			h := planClaimHandover(dir, "fresh", handoffRecord{Session: "old"}, true)
			if kind != "switch" {
				intervene(t, s)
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
			intervene(t, claimledger.NewStore(usageStoreDir(dir)))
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

func TestSwitchRetryEndedSuccessor(t *testing.T) {
	for _, step := range []string{"holder", "open", "release"} {
		t.Run(step, func(t *testing.T) {
			dir := interruptedMove(t, step)
			s := claimledger.NewStore(usageStoreDir(dir))
			if n, err := s.CloseAllForSession("fresh", "", claimledger.OutcomeAbandoned, time.Now()); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			recoverMove(t, dir)
			rows, err := s.ReadAll()
			if err != nil || len(rows) != 3 || !rows[2].IsOpen() || rows[2].SessionID != "fresh" {
				t.Fatal(rows, err)
			}
		})
	}
}

func monitorOwner(t *testing.T, s *claimledger.Store) func() {
	t.Helper()
	stop, done := make(chan struct{}), make(chan struct{})
	started := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			rows, err := s.ReadActiveShards()
			if i == 0 {
				close(started)
			}
			count := 0
			for _, e := range rows {
				if e.IsOpen() {
					count++
				}
			}
			if err != nil || count != 1 {
				t.Errorf("snapshot %v %v", rows, err)
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	<-started
	return func() { close(stop); <-done }
}

func TestHolderContinuousTransfer(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, "old", briefItemID, time.Hour)
	s := claimledger.NewStore(usageStoreDir(dir))
	defer monitorOwner(t, s)()
	writeUsageHandoff(dir, "old", 100)
	startupFrom(t, dir, "fresh", "old")
	wantHeld(t, dir, "fresh", briefItemID)
}

func intervene(t *testing.T, s *claimledger.Store) {
	t.Helper()
	rows, err := s.ReadActiveShards()
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	e := claimledger.Episode{WorkItemID: briefItemID, SessionID: "foreign", AgentID: "__root__", SwitchID: "intervening"}
	if _, _, err := s.Open("foreign", e, claimledger.Sharing{Transfer: rows[0].ID}); err != nil {
		t.Fatal(err)
	}
}
