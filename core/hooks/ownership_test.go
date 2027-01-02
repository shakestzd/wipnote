package hooks

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/sessionmove"
	"github.com/shakestzd/wipnote/core/spawnqueue"
	"github.com/shakestzd/wipnote/core/workitem"
)

func TestOwnershipStart(t *testing.T) {
	for _, h := range []Harness{HarnessClaude, HarnessCodex, HarnessAntigravity} {
		t.Run(h.String(), func(t *testing.T) {
			dir := resumeWorkProject(t)
			writeUsageHandoff(dir, ledgerTestSessionID, 100)
			t.Setenv(HandoffFromEnv, ledgerTestSessionID)
			res, err := SessionStart(&CloudEvent{Harness: h, SessionID: "fresh", Source: "startup"}, dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{briefItemID, "Inspect logs", "builder", "checker", "Run examples"} {
				if !strings.Contains(res.AdditionalContext, want) {
					t.Errorf("missing %s", want)
				}
			}
			checkOwnership(t, dir)
			old, err := SessionStart(&CloudEvent{Harness: h, SessionID: ledgerTestSessionID, Source: "resume"}, dir)
			if err != nil || !strings.Contains(old.AdditionalContext, "fresh") || strings.Contains(strings.TrimSpace(old.AdditionalContext), "\n") {
				t.Fatalf("old resume %+v %v", old, err)
			}
			wantHeld(t, dir, ledgerTestSessionID, "")
			wantHeld(t, dir, "fresh", briefItemID)
		})
	}
}

func checkOwnership(t *testing.T, dir string) {
	t.Helper()
	wantHeld(t, dir, "fresh", briefItemID)
	if openIn(t, dir, ledgerTestSessionID) != 0 || len(shardOf(t, dir, "fresh")) != 1 {
		t.Error("expected one owner and one new episode")
	}
	store := filepath.Join(dir, ".wipnote")
	family := agent.SessionFamilyFor(dir, "fresh")
	if family != ledgerTestSessionID {
		t.Errorf("family %q", family)
	}
	p, err := workitem.Open(store, "test")
	if err != nil {
		t.Fatal(err)
	}
	tasks := p.Tasks(family, "")
	list, err := tasks.List()
	if err != nil || len(list) != 1 {
		t.Errorf("tasks %v %v", list, err)
	} else {
		subject := "Edited"
		if _, err := tasks.Update(workitem.TaskInput{TaskID: list[0].ID, Subject: &subject}); err != nil {
			t.Fatal(err)
		}
	}
	q, err := spawnqueue.List(filepath.Join(store, "delegate", spawnqueue.FileName))
	if err != nil || len(q) != 3 || q[0].Spec.CallerSession != "fresh" || q[1].Spec.CallerSession != ledgerTestSessionID || q[2].Spec.CallerSession != "other" {
		t.Errorf("wrong queue ownership %v", err)
	}
	runs, err := delegationledger.NewStore(store).ReadAll()
	if err != nil || len(runs) != 2 || strings.Join(runs[0].Callers(), ",") != "fresh" {
		t.Errorf("wrong receivers %v %v", runs, err)
	}
}

func TestOwnershipBriefOverflow(t *testing.T) {
	st := &resumeState{}
	for i := 0; i < 30; i++ {
		st.History = append(st.History, resumeItem{ID: fmt.Sprintf("item-%02d", i), Title: strings.Repeat("x", 150), Steps: []resumeStep{{Text: fmt.Sprintf("Check %02d", i)}}})
	}
	out := renderResumeBrief(st)
	if len(out) > 2500 || !strings.Contains(out, "wipnote context-pack") {
		t.Errorf("missing detail command or over limit (%d)", len(out))
	}
	for i := 0; i < 30; i++ {
		if !strings.Contains(out, fmt.Sprintf("item-%02d — Check %02d", i, i)) {
			t.Fatalf("lost action %d", i)
		}
	}
}

func TestOwnershipFailedWriteRetriesOnResume(t *testing.T) {
	dir := resumeWorkProject(t)
	writeUsageHandoff(dir, ledgerTestSessionID, 100)
	path := filepath.Join(dir, ".wipnote", "delegate", spawnqueue.FileName)
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	startupFrom(t, dir, "fresh", ledgerTestSessionID)
	if _, used := readHandoffLog(dir); !used[ledgerTestSessionID].IsZero() {
		t.Error("consumed before queue moved")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".saved", path); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := SessionStart(&CloudEvent{SessionID: "fresh", Source: "resume"}, dir); err != nil {
			t.Fatal(err)
		}
	}
	checkOwnership(t, dir)
	if _, used := readHandoffLog(dir); used[ledgerTestSessionID].IsZero() {
		t.Error("never consumed")
	}
	checkSwitchIDs(t, dir)
	if data, err := os.ReadFile(handoffsLog(dir)); err != nil || strings.Count(string(data), "consumed_by") != 1 {
		t.Errorf("consumption %s %v", data, err)
	}
}

func TestOwnershipEachGap(t *testing.T) {
	for _, gap := range []string{"intent", "queue", "workers", "family", "state", "holder", "open", "release", "brief"} {
		t.Run(gap, func(t *testing.T) {
			dir := resumeWorkProject(t)
			path := writeUsageHandoff(dir, ledgerTestSessionID, 100)
			newest, _ := readHandoffLog(dir)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			stop := errors.New("power off")
			tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
			tx.after = func(step string) error {
				if step == "open" {
					html := briefItemHTML(briefItemID, "After transfer", []string{"Check receipt"}, briefContent, "")
					if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", briefItemID+".html"), []byte(html), 0644); err != nil {
						t.Fatal(err)
					}
				}
				if step == gap {
					return stop
				}
				return nil
			}
			if _, _, err := tx.run(); !errors.Is(err, stop) {
				t.Fatalf("gap %s: %v", gap, err)
			}
			if _, used := readHandoffLog(dir); !used[ledgerTestSessionID].IsZero() {
				t.Fatal("early consumption")
			}
			body, err := os.ReadFile(path)
			if err != nil || (gap != "brief" && !bytes.Equal(before, body)) {
				t.Fatal("rendered before transfer")
			}
			if gap == "brief" {
				if !strings.Contains(string(body), "Check receipt") {
					t.Fatal("brief rendered before last ownership write")
				}
				wantHeld(t, dir, "fresh", briefItemID)
			}
			res, err := SessionStart(&CloudEvent{SessionID: "fresh", Source: "resume"}, dir)
			if err != nil || !strings.Contains(res.AdditionalContext, "# Handoff from") {
				t.Fatalf("retry %+v %v", res, err)
			}
			checkOwnership(t, dir)
			checkSwitchIDs(t, dir)
		})
	}
}

func checkSwitchIDs(t *testing.T, dir string) {
	t.Helper()
	store := filepath.Join(dir, ".wipnote")
	moves, err := sessionmove.Read(store)
	if err != nil {
		t.Fatal(err)
	}
	id := moves[ledgerTestSessionID].ID
	if id == "" {
		t.Fatal("missing switch")
	}
	claims := claimledger.NewStore(store)
	for _, path := range []string{
		handoffsLog(dir), filepath.Join(store, "session-families.json"),
		filepath.Join(store, "sessions", "fresh", "state.json"),
		filepath.Join(store, "delegate", spawnqueue.FileName),
		delegationledger.NewStore(store).Path(), claims.ShardPath("fresh"), claims.ShardPath(ledgerTestSessionID),
	} {
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), id) {
			t.Errorf("missing switch in %s: %v", path, err)
		}
	}
}

// planClaimHandover finds the claims that move with rec. named is true when the launcher named the source session. Then
// its open claims move. After a /clear they move only when the source asked
// for a fresh start, and SessionEnd may have closed them already.
func planClaimHandover(projectDir, sessionID string, rec handoffRecord, named bool) claimHandover {
	h := prepareHandover(projectDir, sessionID, rec, named)
	if h.store == nil {
		return h
	}
	return h.collect()
}

// activeItem is the item the new session works on: the newest claim.
func (h claimHandover) activeItem() string {
	if len(h.claims) == 0 {
		return ""
	}
	return h.claims[len(h.claims)-1].WorkItemID
}

func (h claimHandover) move() string {
	moved, err := h.moveClaims()
	if err != nil {
		LogError("handoff-claim", h.sessionID, err.Error())
	}
	return h.announce(moved)
}
