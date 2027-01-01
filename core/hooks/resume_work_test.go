package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/workitem"
)

func resumeWorkProject(t *testing.T) string {
	t.Helper()
	dir := claimProject(t, briefItemID, "feat-aaaabbbb")
	store := filepath.Join(dir, ".wipnote")
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	putResumeNotes(t, dir, "feat-aaaabbbb")
	p, err := workitem.Open(store, "test")
	if err != nil {
		t.Fatal(err)
	}
	subject := "Inspect logs"
	if _, err := p.Tasks(ledgerTestSessionID, "").Create(workitem.TaskInput{Subject: &subject}); err != nil {
		t.Fatal(err)
	}
	ledger := delegationledger.NewStore(store)
	for _, caller := range []string{ledgerTestSessionID, "unrelated"} {
		name := "builder"
		if caller == "unrelated" {
			name = "outsider"
		}
		if _, err := ledger.Open(delegationledger.Record{CallerSession: caller, Name: name, Mode: "interactive", Harness: "codex", WorkItem: "bug-11111111", Started: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	queue := filepath.Join(store, "delegate")
	if err := os.MkdirAll(queue, 0755); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf(`{"version":1,"id":"q1","state":"waiting","spec":{"caller_session":%q,"name":"checker","work_item":"bug-22222222"}}
{"version":1,"id":"q2","state":"stopped","spec":{"caller_session":%q,"name":"stopped-worker"}}
{"version":1,"id":"q3","state":"waiting","spec":{"caller_session":"other","name":"foreign-worker"}}
`, ledgerTestSessionID, ledgerTestSessionID)
	if err := os.WriteFile(filepath.Join(queue, "spawn-queue.ndjson"), []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResumeWorkTogether(t *testing.T) {
	dir := resumeWorkProject(t)
	brief := BuildResumeBrief(dir, ledgerTestSessionID)
	handoff := savedResumeHandoff(t, dir)
	if !strings.Contains(PreCompact(resumeEvent(dir), dir), brief) {
		t.Error("PreCompact lost state")
	}
	for _, want := range []string{briefItemID, "Parser works", "Run examples", "Inspect logs", "builder", "running", "bug-11111111", "checker", "waiting", "bug-22222222"} {
		if !strings.Contains(handoff, want) {
			t.Errorf("missing %q in handoff %q", want, handoff)
		}
		if !strings.Contains(brief, want) {
			t.Errorf("missing %q in %q", want, brief)
		}
	}
	for _, skip := range []string{"outsider", "stopped-worker", "foreign-worker", "incomplete"} {
		if strings.Contains(brief, skip) {
			t.Error(brief)
		}
	}
}

func TestResumeWorkPriority(t *testing.T) {
	dir := resumeWorkProject(t)
	putResumeNotes(t, dir, briefItemID)
	for i := 0; i < 55; i++ {
		id := fmt.Sprintf("feat-%08x", i)
		holdRoot(t, dir, ledgerTestSessionID, id, time.Hour)
		setClaimItemStatus(t, dir, id, "done")
	}
	out := BuildResumeBrief(dir, ledgerTestSessionID)
	last := -1
	for _, word := range []string{"Run examples", briefItemID, "builder", "checker", "Inspect logs", "feat-aaaabbbb", "(done)"} {
		pos := strings.Index(out, word)
		if pos <= last {
			t.Fatalf("wrong priority for %s in %q", word, out)
		}
		last = pos
	}
	if len(out) >= 2500 {
		t.Fatal(len(out))
	}
}

func TestResumeWorkReadErrors(t *testing.T) {
	t.Setenv("WIPNOTE_DEBUG", "1")
	dir := claimProject(t, briefItemID)
	store := filepath.Join(dir, ".wipnote")
	putResumeNotes(t, dir, briefItemID)
	if err := os.WriteFile(filepath.Join(store, "bugs"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "features", "feat-badbad00.html"), []byte(briefItemHTML("feat-badbad00", "Broken", nil, "", `{"progress_notes":"broken","session_id":"aaaabbbb-cccc-dddd-eeee-ffff00001111"}`)), 0644); err != nil {
		t.Fatal(err)
	}
	out := BuildResumeBrief(dir, ledgerTestSessionID)
	if !strings.Contains(out, "incomplete") || !strings.Contains(out, "Parser works") {
		t.Error(out)
	}
	log, _ := os.ReadFile(filepath.Join(store, "debug.log"))
	for _, want := range []string{"bugs", "feat-badbad00"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("missing %s in %s", want, log)
		}
	}
}

func TestResumeWorkScale(t *testing.T) {
	dir := claimProject(t, briefItemID)
	putResumeNotes(t, dir, briefItemID)
	row := `{"session_id":"another-session","kind":"verified","text":"Reviewed the changed packages and ran the build.","time":"2026-01-01T00:00:00Z"}`
	props := `{"progress_notes":[` + strings.Repeat(row+",", 11) + row + "]}"
	for i := 0; i < 1399; i++ {
		id := fmt.Sprintf("feat-%08x", i)
		html := briefItemHTML(id, "A completed item", []string{"+Test", "+Implement", "+Review"}, briefContent, props)
		if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", id+".html"), []byte(html), 0644); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	out := BuildResumeBrief(dir, ledgerTestSessionID)
	t.Logf("1400 items in %s", time.Since(start))
	if !strings.Contains(out, "Parser works") {
		t.Fatal(out)
	}
}

func TestResumeWorkMissingClaimItem(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, ledgerTestSessionID, "feat-99999999", time.Hour)
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	t.Setenv("WIPNOTE_DEBUG", "1")
	out := BuildResumeBrief(dir, ledgerTestSessionID)
	log, _ := os.ReadFile(filepath.Join(dir, ".wipnote", "debug.log"))
	if !strings.Contains(out, "incomplete") || !strings.Contains(string(log), "feat-99999999") {
		t.Fatalf("%s log %s", out, log)
	}
}
