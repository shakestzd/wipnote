package hooks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
)

func savedResumeHandoff(t *testing.T, dir string) string {
	t.Helper()
	body, err := os.ReadFile(writeUsageHandoff(dir, ledgerTestSessionID, 100))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestResumeClaimInterleavedStart(t *testing.T) {
	dir := claimProject(t, briefItemID)
	holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
	exit := time.Now().UTC()
	closeClaimEpisodesCheap(dir, ledgerTestSessionID, claimledger.OutcomeAbandoned, exit)
	store := claimledger.NewStore(filepath.Join(dir, ".wipnote"))
	rows, err := store.Abandoned(ledgerTestSessionID, exit)
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected a candidate, got %v %v", rows, err)
	}
	// The other session wins after selection and before the resume writes.
	holdRoot(t, dir, "new-owner", briefItemID, 0)
	h := claimHandover{projectDir: dir, source: ledgerTestSessionID, sessionID: ledgerTestSessionID, ended: exit, store: store}
	h.claims = rows
	if took, err := h.moveClaims(); err != nil || len(took) != 0 {
		t.Errorf("restored occupied items: %v, error: %v", took, err)
	}
	wantHeld(t, dir, ledgerTestSessionID, "")
	wantHeld(t, dir, "new-owner", briefItemID)
	for _, out := range []string{BuildResumeBrief(dir, ledgerTestSessionID), savedResumeHandoff(t, dir)} {
		if !strings.Contains(out, briefItemID) || !strings.Contains(out, "held by session new-owner") {
			t.Errorf("missing owner: %s", out)
		}
	}
}

func TestResumeUnreadableActive(t *testing.T) {
	for _, missing := range []bool{true, false} {
		dir := claimProject(t)
		t.Setenv("WIPNOTE_DEBUG", "1")
		holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
		if !missing {
			if err := os.Mkdir(filepath.Join(dir, ".wipnote", "features", briefItemID+".html"), 0755); err != nil {
				t.Fatal(err)
			}
		}
		for _, out := range []string{savedResumeHandoff(t, dir), PreCompact(resumeEvent(dir), dir)} {
			if !strings.Contains(out, "incomplete") || !strings.Contains(out, briefItemID) {
				t.Errorf("missing=%v, got %q", missing, out)
			}
		}
		log, _ := os.ReadFile(filepath.Join(dir, ".wipnote", "debug.log"))
		if !bytes.Contains(log, []byte(briefItemID)) {
			t.Errorf("missing active item diagnostic: %s", log)
		}
	}
}

func TestSessionStartWireGolden(t *testing.T) {
	for _, source := range []string{"startup", "resume", "clear"} {
		t.Run(source, func(t *testing.T) {
			dir := claimProject(t, briefItemID)
			t.Setenv("WIPNOTE_CONTINUE_HANDOFF_B64", "")
			holdRoot(t, dir, ledgerTestSessionID, briefItemID, time.Minute)
			ev := resumeEvent(dir)
			ev.Source = source
			result, err := SessionStart(ev, dir)
			if err != nil {
				t.Fatal(err)
			}
			var wire bytes.Buffer
			if err := emitClaudeResponseForEvent(&wire, "SessionStart", result); err != nil {
				t.Fatal(err)
			}
			name := "session_start"
			if source == "resume" {
				name = "session_resume"
			}
			want, err := os.ReadFile("testdata/" + name + ".golden")
			if err != nil || !bytes.Equal(wire.Bytes(), want) {
				t.Fatalf("golden error=%v, got %s", err, wire.Bytes())
			}
		})
	}
}
