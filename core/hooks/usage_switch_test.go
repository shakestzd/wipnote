package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func switchEvent(t *testing.T, mode string) (string, *CloudEvent) {
	t.Helper()
	dir := claimProject(t, briefItemID)
	putResumeNotes(t, dir, briefItemID)
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	if mode != "" {
		if err := os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(`{"usage":{"fresh_start":"`+mode+`"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ev := resumeEvent(dir)
	ev.TranscriptPath = transcriptAt(t, dir, 250000, time.Now().Add(-time.Second))
	ev.Prompt = "deliver this once"
	return dir, ev
}

func switchPrompt(t *testing.T, e *CloudEvent) *HookResult {
	t.Helper()
	r, err := UserPrompt(e)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSwitchPlain(t *testing.T) {
	dir, e := switchEvent(t, "")
	holdRoot(t, dir, e.SessionID, briefItemID, time.Minute)
	r := switchPrompt(t, e)
	if r.Decision != "block" || !strings.Contains(r.Reason, "/clear") || !strings.Contains(r.Reason, "wipnote usage keep") || strings.Contains(r.Reason, "\n") {
		t.Fatalf("%+v", r)
	}
	if r := switchPrompt(t, e); r.Decision != "block" || !strings.Contains(r.Reason, "held") {
		t.Fatal(r)
	}
	endByClear(t, dir, e.SessionID, false)
	if got := afterClear(dir, "new"); strings.Count(got, e.Prompt) != 1 {
		t.Fatal(got)
	}
	wantHeld(t, dir, "new", briefItemID)
	if strings.Contains(afterClear(dir, "other"), e.Prompt) || ClaimHeldPrompt(dir, e.SessionID, e.TranscriptPath).Text != "" {
		t.Fatal("second delivery")
	}
}

func TestSwitchModes(t *testing.T) {
	for mode, want := range map[string]string{"ask": "switch", "invalid": "auto", "auto": "/clear"} {
		t.Run(mode, func(t *testing.T) {
			_, e := switchEvent(t, mode)
			r := switchPrompt(t, e)
			if r.Decision != "block" || !strings.Contains(r.Reason, want) || !strings.Contains(r.Reason, "keep") {
				t.Fatal(r)
			}
		})
	}
}

func TestSwitchRechecks(t *testing.T) {
	dir, e := switchEvent(t, "")
	thresholdStop(t, e)
	launch := backgroundBash(dir, "toolu_A", "late-run", "Build")
	launch.SessionID = e.SessionID
	PostToolUseRecord(launch)
	if r := switchPrompt(t, e); r.Decision == "block" || !strings.Contains(r.SystemMessage, "late-run") {
		t.Fatal(r)
	}
}

func TestSwitchColdFirst(t *testing.T) {
	dir, e := switchEvent(t, "")
	e.TranscriptPath = transcriptAt(t, t.TempDir(), 260000, time.Now().Add(-2*time.Hour))
	setClaimItemStatus(t, dir, briefItemID, "in-progress")
	if r := switchPrompt(t, e); r.Decision != "block" || !strings.Contains(r.Reason, "Send it again") {
		t.Fatal(r)
	}
	if r := switchPrompt(t, e); r.Decision == "block" {
		t.Fatal(r)
	}
}

func switchFixture(t *testing.T, name, got string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "usage_switch", name+".txt"))
	if err != nil || got != strings.TrimSuffix(string(data), "\n") {
		t.Fatalf("%s %q %v", name, got, err)
	}
}

func TestSwitchPinned(t *testing.T) {
	for _, source := range []string{"startup", "resume", "clear"} {
		dir, e := switchEvent(t, "")
		e.TranscriptPath = transcriptAt(t, t.TempDir(), 200000, time.Now())
		e.Source = source
		switchFixture(t, source, usageSessionStart(e, dir, e.SessionID))
		if r := switchPrompt(t, e); r.Decision == "block" {
			t.Fatal(r)
		}
	}
	dir, e := switchEvent(t, "off")
	setClaimItemStatus(t, dir, briefItemID, "in-progress")
	r := thresholdStop(t, e)
	p := switchPrompt(t, e)
	switchFixture(t, "off", r.Decision+"|"+r.Reason+"|"+r.SystemMessage+"|"+p.Decision+"|"+p.SystemMessage)
}

func TestSwitchTwoClears(t *testing.T) {
	dir, e := switchEvent(t, "")
	original := switchHarness
	t.Cleanup(func() { switchHarness = original })
	terminal := "a"
	switchHarness = func() (string, bool) { return terminal, true }
	if r := switchPrompt(t, e); r.Decision != "block" {
		t.Fatal(r)
	}
	endByClear(t, dir, e.SessionID, false)
	terminal = "b"
	other := *e
	other.SessionID = "another"
	other.Prompt = "second request"
	html := briefItemHTML(briefItemID, "Parser", nil, "", strings.ReplaceAll(exitNotes, ledgerTestSessionID, other.SessionID))
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", briefItemID+".html"), []byte(html), 0644); err != nil {
		t.Fatal(err)
	}
	if r := switchPrompt(t, &other); r.Decision != "block" {
		t.Fatal(r)
	}
	endByClear(t, dir, other.SessionID, false)
	terminal = "a"
	if got := afterClear(dir, "first"); !strings.Contains(got, e.Prompt) || strings.Contains(got, other.Prompt) {
		t.Fatal(got)
	}
	terminal = "b"
	if got := afterClear(dir, "second"); !strings.Contains(got, other.Prompt) || strings.Contains(got, e.Prompt) {
		t.Fatal(got)
	}
}

func TestSwitchModClaim(t *testing.T) {
	dir, e := switchEvent(t, "")
	if got := PrepareSwitch(dir, e); got.Action != "switch" {
		t.Fatal(got)
	}
	if got := PendingSwitch(dir, e.SessionID); got != "" {
		t.Fatal(got)
	}
	endByClear(t, dir, e.SessionID, false)
	if got := afterClear(dir, "fresh"); strings.Contains(got, e.Prompt) {
		t.Fatal(got)
	}
	for range 2 {
		if got := PendingSwitch(dir, "fresh"); got != e.Prompt {
			t.Fatalf("pending %q", got)
		}
	}
	if got := PendingSwitch(dir, "other"); got != "" {
		t.Fatal(got)
	}
	if r := switchPrompt(t, e); r.Decision != "block" {
		t.Fatal(r)
	}
	e.SessionID = "fresh"
	e.TranscriptPath = ""
	if r := switchPrompt(t, e); r.Decision == "block" {
		t.Fatal(r)
	}
	if got := PendingSwitch(dir, "fresh"); got != "" {
		t.Fatal(got)
	}
}

func TestSwitchKeepSession(t *testing.T) {
	dir, e := switchEvent(t, "ask")
	if got := PrepareSwitch(dir, e); got.Action != "ask" {
		t.Fatal(got)
	}
	if err := KeepSession(dir, e.SessionID); err != nil {
		t.Fatal(err)
	}
	if r := switchPrompt(t, e); r.Decision == "block" {
		t.Fatal(r)
	}
	if got := afterClear(dir, "new"); strings.Contains(got, e.Prompt) {
		t.Fatal(got)
	}
}

func TestSwitchFailedClear(t *testing.T) {
	dir, e := switchEvent(t, "")
	if got := PrepareSwitch(dir, e); got.Action != "switch" {
		t.Fatal(got)
	}
	if err := ManualSwitch(dir, e.SessionID); err != nil {
		t.Fatal(err)
	}
	endByClear(t, dir, e.SessionID, false)
	if got := afterClear(dir, "new"); !strings.Contains(got, e.Prompt) {
		t.Fatal(got)
	}
}

func TestSwitchReadyCold(t *testing.T) {
	dir, e := switchEvent(t, "")
	e.TranscriptPath = transcriptAt(t, t.TempDir(), 260000, time.Now().Add(-2*time.Hour))
	if got := PrepareSwitch(dir, e); got.Action != "leave" {
		t.Fatal(got)
	}
	if r := switchPrompt(t, e); r.Decision != "block" || !strings.Contains(r.Reason, "Send it again") {
		t.Fatal(r)
	}
	if r := switchPrompt(t, e); r.Decision == "block" {
		t.Fatal(r)
	}
}

func TestSwitchReservedClear(t *testing.T) {
	dir, e := switchEvent(t, "")
	if r := thresholdStop(t, e); !strings.Contains(r.SystemMessage, "wipnote usage keep") {
		t.Error(r.SystemMessage)
	}
	if r := switchPrompt(t, e); r.Decision != "block" {
		t.Fatal(r)
	}
	endByClear(t, dir, e.SessionID, false)
	old := switchHarness
	t.Cleanup(func() { switchHarness = old })
	switchHarness = func() (string, bool) { return "unrelated", true }
	if got := afterClear(dir, "stranger"); strings.Contains(got, "Run examples") {
		t.Errorf("stole the handoff: %s", got)
	}
	switchHarness = old
	if got := afterClear(dir, "right"); !strings.Contains(got, e.Prompt) {
		t.Error(got)
	}
}

func TestSwitchLostClaim(t *testing.T) {
	dir, e := switchEvent(t, "")
	if got := PrepareSwitch(dir, e); got.Action != "switch" {
		t.Fatal(got)
	}
	endByClear(t, dir, e.SessionID, false)
	afterClear(dir, "fresh")
	if got := PendingSwitch(dir, "fresh"); got != e.Prompt {
		t.Fatal(got)
	}
	if got := ClaimHeldPrompt(dir, e.SessionID, e.TranscriptPath); got.Text != e.Prompt {
		t.Fatal(got)
	}
	e.SessionID = "fresh"
	e.TranscriptPath = ""
	if r := switchPrompt(t, e); r.Decision != "block" {
		t.Fatal("ran after losing the claim")
	}
}
