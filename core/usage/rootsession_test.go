package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// storeSwitch is when the first threshold event of these stores was recorded.
var storeSwitch = time.Date(2027, 1, 1, 23, 37, 47, 0, time.UTC)

// reportOf scans root and computes the figures that `wipnote usage` prints.
func reportOf(t *testing.T, store, root string, since, now time.Time) FreshReport {
	t.Helper()
	agg, err := Scan(ScanOptions{Root: root, Since: since})
	if err != nil {
		t.Fatal(err)
	}
	return agg.FreshStart(ReadFreshLog(store), since, now)
}

// workerCalls is three cheap calls after the switch.
func workerCalls(t *testing.T, store, root, session string) {
	t.Helper()
	at := storeSwitch.Add(2 * time.Hour)
	writeLines(t, projectTranscript(root, store, session), startedIn(filepath.Dir(store)),
		assistantLine("w1", at, 10_000, 0, 0, 0, 0, false),
		assistantLine("w2", at, 10_000, 0, 0, 0, 0, false),
		assistantLine("w3", at, 10_000, 0, 0, 0, 0, false))
}

// Each way in which the store knows a worker keeps its calls out of the
// figure: the person's session costs the same before and after the switch.
func TestUnitsPerCall_LeavesEveryKnownWorkerOut(t *testing.T) {
	for name, know := range map[string]func(t *testing.T, store string){
		"delegation ledger": func(t *testing.T, store string) {
			_, err := delegationledger.NewStore(store).Open(delegationledger.Record{Mode: delegationledger.ModeOneshot,
				Harness: "claude-print", Started: storeSwitch, WorkerSessions: []string{"before-its-clear", "worker"}})
			if err != nil {
				t.Fatal(err)
			}
		},
		"run folder": func(t *testing.T, store string) {
			writeLines(t, filepath.Join(store, "delegate", "runs", "dlg-0123456789ab", "events-worker.ndjson"), `{"v":1}`)
		},
		"threshold event": func(t *testing.T, store string) {
			e := opened("worker", 250_000, 1, storeSwitch.Add(time.Hour))
			e.Root = false
			if err := AppendThreshold(store, e); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, root := t.TempDir(), t.TempDir()
			writeLines(t, projectTranscript(root, store, "person"), startedIn(filepath.Dir(store)),
				assistantLine("a", storeSwitch.Add(-time.Hour), 200_000, 0, 0, 0, 0, false),
				assistantLine("b", storeSwitch.Add(time.Hour), 200_000, 0, 0, 0, 0, false))
			workerCalls(t, store, root, "worker")
			if err := AppendThreshold(store, opened("person", 250_000, 1, storeSwitch)); err != nil {
				t.Fatal(err)
			}
			know(t, store)
			got := reportOf(t, store, root, storeSwitch.Add(-20*24*time.Hour), storeSwitch.Add(8*24*time.Hour)).Cost
			if !got.Compared || got.Change != 0 || got.After.Calls != 1 {
				t.Errorf("before %+v after %+v change %+.0f%%, want no change", got.Before, got.After, got.Change*100)
			}
		})
	}
}

// The ledger decides for the other figures too, also when the event itself
// says root.
func TestRootSession_IsTheSameForEveryFigure(t *testing.T) {
	store, root := t.TempDir(), t.TempDir()
	e := opened("worker", 250_000, 1, storeSwitch)
	if err := AppendThreshold(store, e); err != nil {
		t.Fatal(err)
	}
	for _, h := range []HandoffRecord{ready(e, 1), taken(e, 2, "worker2")} {
		if err := appendRecord(HandoffsPath(store), h); err != nil {
			t.Fatal(err)
		}
	}
	workerCalls(t, store, root, "worker2")
	if _, err := delegationledger.NewStore(store).Open(delegationledger.Record{Mode: delegationledger.ModeInteractive,
		Harness: "claude", Started: storeSwitch, WorkerSessions: []string{"worker", "worker2"}}); err != nil {
		t.Fatal(err)
	}
	got := reportOf(t, store, root, storeSwitch.Add(-20*24*time.Hour), storeSwitch.Add(24*time.Hour))
	if got.DelegateEvents != 1 || got.PickUp.Ready != 0 || got.Cost.After.Calls != 0 || got.FirstCall.Sessions != 0 || got.Reads.Sessions != 0 || got.NoTranscript != 0 {
		t.Errorf("a worker counts as a root session: %+v", got)
	}
}

func TestUnreadableDelegationLedgerIsReported(t *testing.T) {
	store := t.TempDir()
	path := filepath.Join(store, delegationledger.FileName)
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if bad := ReadFreshLog(store).Unreadable; len(bad) != 1 || bad[0].Path != path {
		t.Errorf("unreadable = %v, want %s", bad, path)
	}
}

// Without the run folders a worker can count as root, so the report names them.
// A file in the folder's place fails for root too, which no mode bit does.
func TestUnreadableRunFolderIsReported(t *testing.T) {
	store := t.TempDir()
	path := filepath.Join(store, "delegate", "runs")
	writeLines(t, path, "not a folder")
	if bad := ReadFreshLog(store).Unreadable; len(bad) != 1 || bad[0].Path != path {
		t.Errorf("unreadable = %v, want %s", bad, path)
	}
}
