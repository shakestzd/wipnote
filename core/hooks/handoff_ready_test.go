package hooks

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/workitem"
)

func thresholdEvent(t *testing.T, dir string) *CloudEvent {
	ev := resumeEvent(dir)
	ev.TranscriptPath = transcriptAt(t, dir, 260000, time.Now())
	ev.Prompt = "continue"
	return ev
}

func thresholdStop(t *testing.T, ev *CloudEvent) *HookResult {
	t.Helper()
	r, err := Stop(ev)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHandoffReadyClaims(t *testing.T) {
	data, err := os.ReadFile("testdata/handoff_ready/session.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Items []struct {
			ID, Want   string
			Properties json.RawMessage
		}
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	dir := claimProject(t)
	for i, it := range fixture.Items {
		html := briefItemHTML(it.ID, "Work", nil, "", string(it.Properties))
		if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", it.ID+".html"), []byte(html), 0644); err != nil {
			t.Fatal(err)
		}
		holdRoot(t, dir, ledgerTestSessionID, it.ID, time.Duration(2-i)*time.Hour)
	}
	ev := thresholdEvent(t, dir)
	r := thresholdStop(t, ev)
	if r.Decision != "block" || strings.Contains(r.SystemMessage, "/clear") {
		t.Errorf("%+v", r)
	}
	for _, it := range fixture.Items {
		if !strings.Contains(r.Reason, it.Want) {
			t.Errorf("missing %s in %s", it.Want, r.Reason)
		}
	}
	if r := thresholdStop(t, ev); r.Decision == "block" || !strings.Contains(r.SystemMessage, "next action") {
		t.Errorf("repeat %+v", r)
	}
	for _, it := range fixture.Items {
		putResumeNotes(t, dir, it.ID)
	}
	if r := thresholdStop(t, ev); r.Decision == "block" || !strings.Contains(r.SystemMessage, "Handoff saved") {
		t.Errorf("repaired %+v", r)
	}
}

func TestHandoffReadyLateRun(t *testing.T) {
	dir := claimProject(t, briefItemID)
	putResumeNotes(t, dir, briefItemID)
	ev := thresholdEvent(t, dir)
	if r := thresholdStop(t, ev); !strings.Contains(r.SystemMessage, "Handoff saved") {
		t.Fatalf("no claim with session note %+v", r)
	}
	launch := backgroundBash(dir, "toolu_A", "late-run", "Build")
	launch.SessionID = ledgerTestSessionID
	PostToolUseRecord(launch)
	for i := 0; i < 2; i++ {
		r, err := UserPrompt(ev)
		if err != nil || !strings.Contains(r.SystemMessage, "late-run") || r.Decision == "block" {
			t.Fatalf("prompt %+v %v", r, err)
		}
	}
	r := thresholdStop(t, ev)
	if r.Decision != "block" || !strings.Contains(r.Reason, "late-run") || strings.Contains(r.Reason, "wipnote note") {
		t.Errorf("late %+v", r)
	}
	if r := thresholdStop(t, ev); r.Decision == "block" || !strings.Contains(r.SystemMessage, "late-run") {
		t.Errorf("repeat %+v", r)
	}
}

func TestHandoffReadyRules(t *testing.T) {
	for _, tc := range []struct{ name, props, want string }{
		{"nothing", "", "wipnote wip"},
		{"stale", exitNotes, "next action"},
		{"question", briefQuestions, "Which cap do we use?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := claimProject(t)
			if tc.props != "" {
				html := strings.Replace(briefItemHTML(briefItemID, "Work", nil, "", tc.props), "<article", `<article data-updated="2026-01-03T00:00:00Z"`, 1)
				if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", briefItemID+".html"), []byte(html), 0644); err != nil {
					t.Fatal(err)
				}
				holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
			}
			r := thresholdStop(t, thresholdEvent(t, dir))
			if r.Decision != "block" || !strings.Contains(r.Reason, tc.want) || strings.Contains(r.Reason, "Already settled") {
				t.Errorf("%+v", r)
			}
		})
	}
}

func TestHandoffReadyReadOnly(t *testing.T) {
	dir := claimProject(t)
	p, err := workitem.Open(filepath.Join(dir, ".wipnote"), "test")
	if err != nil {
		t.Fatal(err)
	}
	subject := "Check transfer"
	if _, err := p.Tasks(ledgerTestSessionID, "").Create(workitem.TaskInput{Subject: &subject}); err != nil {
		t.Fatal(err)
	}
	if err := p.Tasks(ledgerTestSessionID, briefItemID).MoveUnfinished(); err == nil {
		t.Fatal("expected missing destination")
	}
	putResumeNotes(t, dir, briefItemID)
	ev := thresholdEvent(t, dir)
	before := storeBytes(t, dir)
	msg := checkThreshold(ev, dir, ledgerTestSessionID).missing
	if !strings.Contains(msg, "Retry") || !strings.Contains(msg, "task move") || !strings.Contains(msg, briefItemID) {
		t.Error(msg)
	}
	if after := storeBytes(t, dir); !maps.Equal(before, after) {
		t.Fatal(changed(before, after))
	}
}

func TestHandoffReadyCloudWorker(t *testing.T) {
	dir := resumeWorkProject(t)
	putResumeNotes(t, dir, briefItemID)
	if r := thresholdStop(t, thresholdEvent(t, dir)); r.Decision == "block" || !strings.Contains(r.SystemMessage, "Handoff saved") {
		t.Errorf("%+v", r)
	}
}

func TestHandoffReadyAfterEdit(t *testing.T) {
	dir := resumeWorkProject(t)
	putResumeNotes(t, dir, briefItemID)
	appendCanonicalToolEvent(dir, ledgerTestSessionID, canonicalToolEvent{Tool: "Edit", Summary: "main.go", TS: 1767398400})
	ev := thresholdEvent(t, dir)
	ev.TranscriptPath = transcriptAt(t, dir, 260000, time.Now().Add(-2*time.Hour))
	r, err := UserPrompt(ev)
	if err != nil || r.Decision == "block" || !strings.Contains(r.SystemMessage, "next action") || strings.Contains(r.SystemMessage, "/clear") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestHandoffReadyCloudAndLocal(t *testing.T) {
	dir := resumeWorkProject(t)
	putResumeNotes(t, dir, briefItemID)
	launch := backgroundBash(dir, "toolu_B", "local-build", "Build")
	launch.SessionID = ledgerTestSessionID
	PostToolUseRecord(launch)
	r := thresholdStop(t, thresholdEvent(t, dir))
	if r.Decision != "block" || !strings.Contains(r.Reason, "local-build") || strings.Contains(r.Reason, "builder") {
		t.Fatalf("%+v", r)
	}
}

func TestHandoffReadyQuestionRepeat(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	html := briefItemHTML(briefItemID, "Work", nil, "", briefQuestions)
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", briefItemID+".html"), []byte(html), 0644); err != nil {
		t.Fatal(err)
	}
	ev := thresholdEvent(t, dir)
	ev.LastAssistantMessage = "Which cap do we use?"
	if r := thresholdStop(t, ev); r.Decision != "block" || !strings.Contains(r.Reason, "Which cap do we use?") {
		t.Errorf("%+v", r)
	}
	if r := thresholdStop(t, ev); r.Decision == "block" {
		t.Errorf("repeat %+v", r)
	}
}

func TestHandoffReadyClippedAction(t *testing.T) {
	dir := claimProject(t, briefItemID, "feat-other")
	putResumeNotes(t, dir, briefItemID)
	putResumeNotes(t, dir, "feat-other")
	holdRoot(t, dir, ledgerTestSessionID, "feat-other", time.Hour)
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	st := loadResumeState(dir, ledgerTestSessionID, "")
	body := "- 2026-01-02T00:00:00Z next: Run examples\n# Resume: " + briefItemID + "\nfeat-other — Parser\n## State of work\n- 2026-01-02T00:00:00Z next: R…"
	if msg := handoffMissing(st, body, ledgerTestSessionID, time.Time{}, nil); !strings.Contains(msg, "Shorten the next action") {
		t.Errorf("accepted clipped action: %q", msg)
	}
}

func TestReadinessExplainsNoteOrder(t *testing.T) {
	got := actionLine(briefItemID)
	if !strings.Contains(got, "after any state note") || !strings.Contains(got, "--kind next") {
		t.Fatal(got)
	}
}
