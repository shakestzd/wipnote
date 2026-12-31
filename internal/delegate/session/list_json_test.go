package session

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// rowKeys marshals v and returns its JSON object keys, sorted.
func rowKeys(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// The luladoc page reads `delegate list --json`, so its field names are a
// contract: a rename or a removal breaks the page (feat-1d119fff).
func TestListJSON_FieldNamesAreStable(t *testing.T) {
	full := Row{
		Run: "dlg-0123456789ab", Mode: "interactive", Name: "w1", Harness: "claude", Model: "opus",
		WorkItem: "feat-0a1b2c3d", Pane: "w1:p2", State: StateWorking, Detail: "d",
		Sessions: []string{"sid-one"}, Open: true, Group: GroupWorking,
		CallerSession: "sess-caller", Worktree: "/x/wt", Branch: "delegate/w1", PR: PROpen, Started: "2026-12-06T15:00:00Z",
	}
	want := []string{
		"branch", "caller_session", "detail", "group", "harness", "mode", "model", "name",
		"open", "pane", "pr_state", "run", "sessions", "started", "state", "work_item", "worktree",
	}
	if got := rowKeys(t, full); !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON keys\n got %v\nwant %v", got, want)
	}
}

// A spawned worker's row names the session that spawned it, its worktree and
// branch, and its start time in RFC 3339 UTC.
func TestListJSON_SpawnedWorkerCarriesCallerWorktreeBranchStart(t *testing.T) {
	e := newEnv(t)
	est := time.FixedZone("EST", -5*3600)
	e.deps.Now = func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, est) }
	s := e.spawn("w1")
	wt := t.TempDir() // the worktree folder must exist for the row to name it
	if _, err := UpdateInfo(e.runFolder(s.Run), func(i *Info) {
		i.Worktree, i.Branch = wt, "delegate/w1"
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := List(context.Background(), e.deps, false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	r := rows[0]
	if r.CallerSession != "sess-caller" || r.Worktree != wt ||
		r.Branch != "delegate/w1" || r.Started != "2026-12-06T15:00:00Z" {
		t.Fatalf("row %+v", r)
	}
}

// A row written before these values were known (no caller session, no run
// folder) still lists, and its JSON leaves the unknown fields out.
func TestListJSON_OldRowWithoutValuesStillLists(t *testing.T) {
	e := newEnv(t)
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if _, err := e.deps.Ledger.Open(delegationledger.Record{
		ID: "dlg-00000000aaaa", Mode: delegationledger.ModeOneshot, Harness: "codex", Started: started,
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := List(context.Background(), e.deps, false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	want := []string{"group", "harness", "mode", "open", "run", "started", "state"}
	if got := rowKeys(t, rows[0]); !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON keys\n got %v\nwant %v", got, want)
	}
	if rows[0].Started != "2026-01-02T03:04:05Z" {
		t.Fatalf("started %q", rows[0].Started)
	}
}
