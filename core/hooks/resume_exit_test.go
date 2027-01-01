package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/workitem"
)

const exitNotes = `{"progress_notes":[{"session_id":"aaaabbbb-cccc-dddd-eeee-ffff00001111","kind":"state","text":"Parser works","time":"2026-01-01T00:00:00Z"},{"session_id":"aaaabbbb-cccc-dddd-eeee-ffff00001111","kind":"next","text":"Run examples","time":"2026-01-02T00:00:00Z"}]}`

func resumeEvent(dir string) *CloudEvent {
	return &CloudEvent{SessionID: ledgerTestSessionID, CWD: dir, Source: "resume", Harness: HarnessClaude}
}

func TestResumeExitCatchUp(t *testing.T) {
	dir := claimProject(t, briefItemID, "feat-aaaa0002", "feat-aaaa0003", "feat-aaaa0004")
	ev := resumeEvent(dir)
	holdRoot(t, dir, ledgerTestSessionID, "feat-aaaa0004", time.Hour)
	closeClaimEpisodesCheap(dir, ledgerTestSessionID, claimledger.OutcomeAbandoned, time.Now().Add(-time.Minute))
	for _, id := range []string{briefItemID, "feat-aaaa0002", "feat-aaaa0003"} {
		holdRoot(t, dir, ledgerTestSessionID, id, time.Second)
	}
	putResumeNotes(t, dir, briefItemID)
	if _, err := SessionEnd(ev, dir); err != nil {
		t.Fatal(err)
	}
	wantHeld(t, dir, ledgerTestSessionID, "")
	setClaimItemStatus(t, dir, "feat-aaaa0002", "done")
	holdRoot(t, dir, "other", "feat-aaaa0003", 0)
	if _, err := SessionStart(ev, dir); err != nil {
		t.Fatal(err)
	}
	wantHeld(t, dir, ledgerTestSessionID, briefItemID)
	CatchUpEndedSessions(dir, "other", false)
	body, err := os.ReadFile(writeUsageHandoff(dir, ledgerTestSessionID, 100))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "Parser works") {
		t.Error(string(body))
	}
	wantHeld(t, dir, ledgerTestSessionID, briefItemID)
	if rows := shardOf(t, dir, ledgerTestSessionID); len(rows) != 5 || openIn(t, dir, ledgerTestSessionID) != 1 || rows[1].Outcome != claimledger.OutcomeAbandoned {
		t.Errorf("episodes: %+v", rows)
	}
}

func putResumeNotes(t *testing.T, dir, id string) {
	t.Helper()
	html := briefItemHTML(id, "Parser", []string{"+obsolete", "Review parser", "Run tests"}, "", exitNotes)
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", id+".html"), []byte(html), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestResumeExitHistory(t *testing.T) {
	dir := claimProject(t, briefItemID, "feat-aaaa0002", "feat-aaaa0003")
	putResumeNotes(t, dir, briefItemID)
	holdRoot(t, dir, ledgerTestSessionID, "feat-aaaa0002", time.Minute)
	closeClaimEpisodesCheap(dir, ledgerTestSessionID, claimledger.OutcomeAbandoned, time.Now())
	setClaimItemStatus(t, dir, "feat-aaaa0002", "done")
	for _, out := range []string{BuildResumeBrief(dir, ledgerTestSessionID), PreCompact(resumeEvent(dir), dir)} {
		for _, want := range []string{"Title of feat-aaaa0002", "Parser works", "Run examples", "Review parser", "Run tests"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %s in %q", want, out)
			}
		}
		if strings.Index(out, "feat-aaaa0002") < strings.Index(out, briefItemID) || strings.Contains(out, "obsolete") || strings.Contains(out, "Do it") || strings.Contains(out, "feat-aaaa0003") || len(out) >= 2500 {
			t.Error(out)
		}
	}
}

func TestResumeExitTasks(t *testing.T) {
	dir := claimProject(t, briefItemID)
	if err := agent.RegisterSessionFamily(dir, ledgerTestSessionID, "parent"); err != nil {
		t.Fatal(err)
	}
	p, err := workitem.Open(filepath.Join(dir, ".wipnote"), "test")
	if err != nil {
		t.Fatal(err)
	}
	tasks := p.Tasks("parent", "")
	for _, subject := range []string{"Inspect logs", "Already checked"} {
		task, err := tasks.Create(workitem.TaskInput{Subject: &subject})
		if err != nil {
			t.Fatal(err)
		}
		if subject == "Already checked" {
			if _, err := tasks.Update(workitem.TaskInput{TaskID: task.ID, Status: "completed"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, active := range []bool{false, true} {
		if active {
			holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
			putResumeNotes(t, dir, briefItemID)
		}
		for _, out := range []string{BuildResumeBrief(dir, ledgerTestSessionID), PreCompact(resumeEvent(dir), dir)} {
			if !strings.Contains(out, "Inspect logs") || strings.Contains(out, "Already checked") || active && !strings.Contains(out, "Run examples") {
				t.Errorf("active=%v: %q", active, out)
			}
		}
	}
}

func TestResumeExitInterrupted(t *testing.T) {
	dir := claimProject(t, briefItemID)
	ev := resumeEvent(dir)
	ev.Source = "startup"
	if _, err := SessionStart(ev, dir); err != nil {
		t.Fatal(err)
	}
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Second)
	if !RecordSessionEndNote(ev, dir) {
		t.Fatal("missing exit note")
	}
	ev.Source = "resume"
	if _, err := SessionStart(ev, dir); err != nil {
		t.Fatal(err)
	}
	CatchUpEndedSessions(dir, "other", false)
	wantHeld(t, dir, ledgerTestSessionID, briefItemID)
}

func TestResumeExitReadOnly(t *testing.T) {
	dir := claimProject(t)
	p, err := workitem.Open(filepath.Join(dir, ".wipnote"), "test")
	if err != nil {
		t.Fatal(err)
	}
	subject := "Check transfer"
	tasks := p.Tasks(ledgerTestSessionID, "")
	if _, err := tasks.Create(workitem.TaskInput{Subject: &subject}); err != nil {
		t.Fatal(err)
	}
	if err := p.Tasks(ledgerTestSessionID, briefItemID).MoveUnfinished(); err == nil {
		t.Fatal("expected missing destination")
	}
	setClaimItemStatus(t, dir, briefItemID, "in-progress")
	if out := BuildResumeBrief(dir, ledgerTestSessionID); !strings.Contains(out, subject) {
		t.Error(out)
	}
	if present, err := tasks.HasFamilyTasks(); err != nil || !present {
		t.Fatal("brief moved tasks", err)
	}
}

func TestResumeExitOtherSessionInRootShard(t *testing.T) {
	dir := claimProject(t, briefItemID)
	ev := resumeEvent(dir)
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	if _, err := SessionEnd(ev, dir); err != nil {
		t.Fatal(err)
	}
	holdClaim(t, dir, ledgerTestSessionID, "child", "worker", briefItemID, 0)
	if _, err := SessionStart(ev, dir); err != nil {
		t.Fatal(err)
	}
	if count := openIn(t, dir, ledgerTestSessionID); count != 1 {
		t.Errorf("want only child's claim, got %d", count)
	}
}
