package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/core/usage"
)

// claimProject is a project with one in-progress item per id.
func claimProject(t *testing.T, items ...string) string {
	t.Helper()
	dir := usageTestProject(t)
	t.Setenv(DelegateRunEnv, "")
	t.Setenv(HandoffFromEnv, "")
	for _, id := range items {
		setClaimItemStatus(t, dir, id, "in-progress")
	}
	return dir
}

func setClaimItemStatus(t *testing.T, dir, id, status string) {
	t.Helper()
	html := strings.Replace(briefItemHTML(id, "Title of "+id, []string{"Do it"}, briefContent, ""),
		`data-status="in-progress"`, `data-status="`+status+`"`, 1)
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", id+".html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
}

// holdClaim opens a claim as `wipnote feature start` does, age ago.
func holdClaim(t *testing.T, dir, root, session, agentID, item string, age time.Duration) {
	t.Helper()
	if _, _, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).Open(root, claimledger.Episode{
		WorkItemID: item, SessionID: session, RootSessionID: root, AgentID: agentID, StartedAt: time.Now().UTC().Add(-age),
	}, claimledger.Sharing{Forced: true}); err != nil {
		t.Fatal(err)
	}
}

func holdRoot(t *testing.T, dir, session, item string, age time.Duration) {
	t.Helper()
	holdClaim(t, dir, session, session, db.AgentRootSentinel, item, age)
}

// wantHeld asserts the write guard's own view of a session.
func wantHeld(t *testing.T, dir, session, item string) {
	t.Helper()
	got, ok := canonicalOpenClaim(filepath.Join(dir, ".wipnote"), session)
	if !ok || got != item {
		t.Errorf("guard sees %q for session %s (ok=%v), want %q", got, session, ok, item)
	}
}

func shardOf(t *testing.T, dir, root string) []claimledger.Episode {
	t.Helper()
	eps, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).ReadShard(root)
	if err != nil {
		t.Fatal(err)
	}
	return eps
}

func openIn(t *testing.T, dir, root string) (n int) {
	t.Helper()
	for _, e := range shardOf(t, dir, root) {
		if e.IsOpen() {
			n++
		}
	}
	return n
}

// Claim transfer fixtures exercise the explicit override, including completed items.
func askFreshStart(t *testing.T, dir, sid string) {
	t.Helper()
	if st := ManualFreshStart(dir, sid, transcriptAt(t, dir, 240_000, time.Now()), time.Now(), true); st.Handoff == "" {
		t.Fatal("no handoff written")
	}
}

// endByClear leaves what SessionEnd leaves after /clear: the end note, and
// closed claims unless the hook was cancelled first.
func endByClear(t *testing.T, dir, sid string, cancelled bool) {
	t.Helper()
	RecordSessionEndNote(&CloudEvent{SessionID: sid, Reason: "clear"}, dir)
	if cancelled {
		return
	}
	note, ok := ReadSessionEndNote(dir, sid)
	if !ok {
		t.Fatal("no end note")
	}
	closeSessionClaimsAndLedger(dir, note)
}

func afterClear(dir, sid string) string {
	return usageSessionStart(&CloudEvent{Source: "clear"}, dir, sid)
}

func TestHandoffClaim_NewTabTakesItFromARunningSource(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	writeUsageHandoff(dir, "old", 300_000)

	got := startupFrom(t, dir, "new", "old")

	wantHeld(t, dir, "new", "feat-aaaa0001")
	wantHeld(t, dir, "old", "")
	want := "This session now holds the claim on feat-aaaa0001, taken from session old, which must run `wipnote feature start feat-aaaa0001 --force` to take it back."
	if strings.Count(got, want) != 1 {
		t.Errorf("want the claim sentence once in %q", got)
	}
	if !strings.Contains(got, "# Resume: feat-aaaa0001") || strings.Contains(got, "No active work item") {
		t.Errorf("the brief lost the item: %q", got)
	}
	old := shardOf(t, dir, "old")
	if len(old) != 1 || old[0].Outcome != claimledger.OutcomeReleased {
		t.Errorf("source row = %+v, want one row closed as released", old)
	}
	eps := shardOf(t, dir, "new")
	if len(eps) != 1 {
		t.Fatalf("new shard = %+v, want one row", eps)
	}
	e := eps[0]
	if e.SessionID != "new" || e.RootSessionID != "new" || e.AgentID != "__root__" || !e.IsOpen() || time.Since(e.StartedAt) > time.Minute {
		t.Errorf("new row = %+v, want what feature start writes", e)
	}
}

func TestHandoffClaim_TwoLaunchesOneWinner(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002")
	holdRoot(t, dir, "old", "feat-aaaa0001", 2*time.Hour)
	holdRoot(t, dir, "old", "feat-aaaa0002", time.Hour)
	writeUsageHandoff(dir, "old", 300_000)
	t.Setenv(HandoffFromEnv, "old")

	const launches = 8
	out := make([]string, launches)
	var wg sync.WaitGroup
	for i := range launches {
		wg.Go(func() {
			out[i] = usageSessionStart(&CloudEvent{Source: "startup"}, dir, fmt.Sprintf("new%d", i))
		})
	}
	wg.Wait()

	winners := 0
	for i := range launches {
		open := openIn(t, dir, fmt.Sprintf("new%d", i))
		full := strings.Contains(out[i], "# Handoff from session old")
		if full != (open == 2) || (open != 0 && open != 2) {
			t.Errorf("launch %d: %d open claims, full brief=%v", i, open, full)
		}
		if open == 2 {
			winners++
		}
	}
	if winners != 1 {
		t.Errorf("%d launches took the claims, want 1", winners)
	}
	wantHeld(t, dir, "old", "")
}

func TestHandoffClaim_LeavesSubagentAndSiblingRows(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002", "feat-aaaa0003")
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	holdClaim(t, dir, "old", "old", "agent-7", "feat-aaaa0002", time.Minute)
	holdClaim(t, dir, "old", "sibling", db.AgentRootSentinel, "feat-aaaa0003", time.Minute)
	writeUsageHandoff(dir, "old", 300_000)

	startupFrom(t, dir, "new", "old")

	wantHeld(t, dir, "new", "feat-aaaa0001")
	open := map[string]bool{}
	for _, e := range shardOf(t, dir, "old") {
		open[e.SessionID+"/"+e.AgentID] = e.IsOpen()
	}
	if open["old/__root__"] || !open["old/agent-7"] || !open["sibling/__root__"] {
		t.Errorf("open rows after the move: %v", open)
	}
}

func TestHandoffClaim_SeveralClaimsKeepTheirOrder(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002", "feat-aaaa0003")
	holdRoot(t, dir, "old", "feat-aaaa0002", 3*time.Hour)
	holdRoot(t, dir, "old", "feat-aaaa0003", 2*time.Hour)
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	writeUsageHandoff(dir, "old", 300_000)

	got := startupFrom(t, dir, "new", "old")

	wantHeld(t, dir, "new", "feat-aaaa0001")
	wantHeld(t, dir, "old", "")
	var order []string
	for _, e := range shardOf(t, dir, "new") {
		order = append(order, e.WorkItemID)
	}
	if strings.Join(order, " ") != "feat-aaaa0002 feat-aaaa0003 feat-aaaa0001" {
		t.Errorf("order in the new session = %v", order)
	}
	if !strings.Contains(got, "holds the claims on feat-aaaa0001 (the active one), feat-aaaa0003, feat-aaaa0002, taken from session old") ||
		!strings.Contains(got, "# Resume: feat-aaaa0001") {
		t.Errorf("context does not name the active item first: %q", got)
	}
}

func TestHandoffClaim_ClearAfterAFreshStart(t *testing.T) {
	for name, cancelled := range map[string]bool{"closed as abandoned": false, "SessionEnd cancelled": true} {
		t.Run(name, func(t *testing.T) {
			dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002")
			holdRoot(t, dir, "old", "feat-aaaa0002", 2*time.Hour)
			holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
			askFreshStart(t, dir, "old")
			endByClear(t, dir, "old", cancelled)

			got := afterClear(dir, "new")

			wantHeld(t, dir, "new", "feat-aaaa0001")
			wantHeld(t, dir, "old", "")
			if len(shardOf(t, dir, "new")) != 2 {
				t.Errorf("new shard = %+v, want both claims", shardOf(t, dir, "new"))
			}
			if !strings.Contains(got, "# Resume: feat-aaaa0001") || !strings.Contains(got, "taken from session old") {
				t.Errorf("context does not name the item: %q", got)
			}
		})
	}
}

// Only what the source held when it ended comes back, not a claim it gave up
// or finished earlier.
func TestHandoffClaim_ClearSkipsClaimsEndedBeforeTheSession(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002", "feat-aaaa0003")
	for item, outcome := range map[string]claimledger.Outcome{"feat-aaaa0002": claimledger.OutcomeReleased, "feat-aaaa0003": claimledger.OutcomeAbandoned} {
		holdRoot(t, dir, "old", item, time.Hour)
		if _, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).Close("old", "old", db.AgentRootSentinel, item, outcome, time.Now().Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	holdRoot(t, dir, "old", "feat-aaaa0001", 2*time.Hour)
	askFreshStart(t, dir, "old")
	endByClear(t, dir, "old", false)
	afterClear(dir, "new")
	if eps := shardOf(t, dir, "new"); len(eps) != 1 || eps[0].WorkItemID != "feat-aaaa0001" {
		t.Errorf("new shard = %+v, want only the claim held at the end", eps)
	}
}

func TestHandoffClaim_PlainClearTakesNothing(t *testing.T) {
	stale := func(t *testing.T, dir string) {
		p := writeUsageHandoff(dir, "old", 300_000)
		line := fmt.Sprintf(`{"ts":%q,"session":"old","item":"feat-aaaa0001","path":%q,"context":1,"fresh_start":true}`+"\n",
			time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), p)
		if err := os.WriteFile(handoffsLog(dir), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, prepare := range map[string]func(*testing.T, string){
		"threshold handoff":                     func(_ *testing.T, dir string) { writeUsageHandoff(dir, "old", 300_000) },
		"threshold handoff after a fresh start": func(t *testing.T, dir string) { askFreshStart(t, dir, "old"); writeUsageHandoff(dir, "old", 300_000) },
		"fresh start asked for an hour earlier": stale,
	} {
		for _, cancelled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, cancelled=%v", name, cancelled), func(t *testing.T) {
				dir := claimProject(t, "feat-aaaa0001")
				holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
				prepare(t, dir)
				endByClear(t, dir, "old", cancelled)
				got := afterClear(dir, "new")
				if !strings.Contains(got, "# Handoff from session old") {
					t.Errorf("the brief is still due: %q", got)
				}
				if strings.Contains(got, "now holds") {
					t.Errorf("claims a claim: %q", got)
				}
				wantHeld(t, dir, "new", "")
			})
		}
	}
}

func TestHandoffClaim_NeverAnItemThatIsNotInProgress(t *testing.T) {
	for _, status := range []string{"done", "todo"} {
		dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002")
		holdRoot(t, dir, "old", "feat-aaaa0002", 2*time.Hour)
		holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
		askFreshStart(t, dir, "old")
		setClaimItemStatus(t, dir, "feat-aaaa0001", status)
		endByClear(t, dir, "old", false)
		got := afterClear(dir, "new")
		wantHeld(t, dir, "new", "feat-aaaa0002")
		// A previous item belongs in history, never in the active heading.
		if !strings.Contains(got, "# Resume: feat-aaaa0002") || strings.Contains(got, "# Resume: feat-aaaa0001") {
			t.Errorf("%s item named as current: %q", status, got)
		}
	}
}

func TestHandoffClaim_NeverAnItemAnotherLiveSessionHolds(t *testing.T) {
	const other = "aaaabbbb-cccc-dddd-eeee-ffff00004444"
	for _, ended := range []bool{false, true} {
		t.Run(fmt.Sprintf("other ended=%v", ended), func(t *testing.T) {
			dir := claimProject(t, "feat-aaaa0001")
			holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
			holdRoot(t, dir, other, "feat-aaaa0001", time.Minute)
			writeUsageHandoff(dir, "old", 300_000)
			ledger := sessionledger.NewStore(filepath.Join(dir, ".wipnote"))
			if _, err := ledger.Open(sessionledger.Record{SessionID: other, Harness: "claude_code", ProjectDir: ".", StartedAt: time.Now().Add(-time.Hour)}); err != nil {
				t.Fatal(err)
			}
			if ended {
				if err := ledger.Close(other, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			startupFrom(t, dir, "new", "old")
			if ended {
				wantHeld(t, dir, "new", "feat-aaaa0001")
				return
			}
			wantHeld(t, dir, "new", "")
			wantHeld(t, dir, "old", "feat-aaaa0001")
			wantHeld(t, dir, other, "feat-aaaa0001")
		})
	}
}

func TestHandoffClaim_NeverInAWorkerResumeCompactOrNestedStart(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	writeUsageHandoff(dir, "old", 300_000)
	t.Setenv(HandoffFromEnv, "old")
	for _, source := range []string{"resume", "compact"} {
		usageSessionStart(&CloudEvent{Source: source}, dir, "s-"+source)
		wantHeld(t, dir, "s-"+source, "")
	}
	usageSessionStart(&CloudEvent{Source: "startup", AgentID: "agent-7"}, dir, "sub")
	wantHeld(t, dir, "sub", "")
	t.Setenv(DelegateRunEnv, "dlg-0123456789ab")
	usageSessionStart(&CloudEvent{Source: "startup"}, dir, "worker")
	wantHeld(t, dir, "worker", "")
	wantHeld(t, dir, "old", "feat-aaaa0001")

	t.Setenv(DelegateRunEnv, "")
	startupFrom(t, dir, "new", "old")
	startupFrom(t, dir, "nested", "old") // the variable leaked into a claude started from new
	wantHeld(t, dir, "nested", "")
	wantHeld(t, dir, "new", "feat-aaaa0001")
}

func TestHandoffClaim_WorkerNeverTakesItAfterClear(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	askFreshStart(t, dir, "old")
	endByClear(t, dir, "old", false)
	t.Setenv(DelegateRunEnv, "dlg-0123456789ab")
	afterClear(dir, "worker")
	wantHeld(t, dir, "worker", "")
}

func TestHandoffClaim_PlainClearWithoutTheLeverTakesNothing(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	writeUsageHandoff(dir, "old", 300_000)
	endByClear(t, dir, "old", false)
	if got := claimAfterFreshStart(dir, "new", time.Now()); got != "" {
		t.Errorf("a threshold handoff was used as a fresh start: %q", got)
	}
}

// The claim moves although usage.handoff no longer lets the text through.
func TestHandoffClaim_MovesWithoutTheBrief(t *testing.T) {
	for _, tab := range []bool{true, false} {
		dir := claimProject(t, "feat-aaaa0001")
		holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
		askFreshStart(t, dir, "old")
		if !tab {
			endByClear(t, dir, "old", false)
		}
		t.Setenv(usage.KillSwitchEnv, "off")
		if usage.LoadConfig(dir).Handoff {
			t.Fatal("the lever is still on")
		}
		var got string
		if tab {
			got = startupFrom(t, dir, "new", "old")
		} else {
			got = afterClear(dir, "new")
		}
		wantHeld(t, dir, "new", "feat-aaaa0001")
		if strings.Contains(got, "# Handoff from") || !strings.Contains(got, "now holds the claim on feat-aaaa0001") {
			t.Errorf("tab=%v: %q", tab, got)
		}
	}
}

func TestHandoffClaim_FailedOpenGivesTheClaimBack(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001", "feat-aaaa0002")
	holdRoot(t, dir, "old", "feat-aaaa0002", 2*time.Hour)
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	writeUsageHandoff(dir, "old", 300_000)
	// A folder where the new session's shard belongs makes its open fail.
	shard := claimledger.NewStore(filepath.Join(dir, ".wipnote")).ShardPath("new")
	if err := os.MkdirAll(shard, 0o755); err != nil {
		t.Fatal(err)
	}
	got := startupFrom(t, dir, "new", "old")
	wantHeld(t, dir, "old", "feat-aaaa0001")
	if n := openIn(t, dir, "old"); n != 2 || strings.Contains(got, "now holds") {
		t.Errorf("%d open claims left with the source, context %q", n, got)
	}
	if !strings.Contains(got, "# Handoff from session old") {
		t.Errorf("a ledger failure cost the brief: %q", got)
	}
}

// A relaunch by name offers a used handoff again. That is not a request for a
// fresh start in the old session, so its next /clear claims nothing.
func TestHandoffClaim_ReofferedHandoffIsNotAFreshStart(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	askFreshStart(t, dir, "old")
	startupFrom(t, dir, "new", "old")
	if err := OfferHandoff(dir, "old", time.Now()); err != nil {
		t.Fatal(err)
	}
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Minute)
	endByClear(t, dir, "old", false)
	afterClear(dir, "newer")
	wantHeld(t, dir, "newer", "")
}

// The whole hook names the item, and the first prompt does not repeat it.
func TestHandoffClaim_SessionStartNamesTheItemOnce(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	holdRoot(t, dir, "old", "feat-aaaa0001", time.Hour)
	writeUsageHandoff(dir, "old", 300_000)
	t.Setenv(HandoffFromEnv, "old")
	res, err := SessionStart(&CloudEvent{SessionID: "new", Source: "startup"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(res.AdditionalContext, "now holds the claim on feat-aaaa0001"); n != 1 {
		t.Errorf("claim named %d times in %q", n, res.AdditionalContext)
	}
	wantHeld(t, dir, "new", "feat-aaaa0001")
	if line := activeLineIfChanged(dir, "new", "feat-aaaa0001"); line != "" {
		t.Errorf("the first prompt repeats it: %q", line)
	}
}

// What happens to a claim between the moment it is planned and the move.
func TestHandoffClaim_ChangesWhileItMoves(t *testing.T) {
	const item = "feat-aaaa0001"
	sourceCloses := func(outcome claimledger.Outcome) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			if _, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).Close("old", "old", db.AgentRootSentinel, item, outcome, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, tc := range map[string]struct {
		cleared bool
		change  func(*testing.T, string)
		want    string
	}{
		"item completed":                {false, func(t *testing.T, dir string) { setClaimItemStatus(t, dir, item, "done") }, ""},
		"running source released it":    {false, sourceCloses(claimledger.OutcomeReleased), ""},
		"ended source's end closed it":  {true, sourceCloses(claimledger.OutcomeAbandoned), item},
		"nothing, after a /clear":       {true, func(*testing.T, string) {}, item},
		"item completed after a /clear": {true, func(t *testing.T, dir string) { setClaimItemStatus(t, dir, item, "done") }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := claimProject(t, item)
			holdRoot(t, dir, "old", item, time.Hour)
			askFreshStart(t, dir, "old")
			if tc.cleared {
				endByClear(t, dir, "old", true)
			}
			newest, _ := readHandoffLog(dir)
			h := planClaimHandover(dir, "new", newest["old"], !tc.cleared)
			if h.activeItem() != item {
				t.Fatalf("planned %+v", h.claims)
			}
			tc.change(t, dir)
			said := h.move()
			wantHeld(t, dir, "new", tc.want)
			if (said != "") != (tc.want != "") {
				t.Errorf("said %q", said)
			}
		})
	}
}
