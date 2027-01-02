package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// heldIn holds prompt in session "old", whose last call was ten minutes ago.
func heldIn(t *testing.T, dir, prompt string) (transcript string) {
	t.Helper()
	if writeUsageHandoff(dir, "old", 300_000) == "" {
		t.Fatal("no handoff")
	}
	if err := writeSessionFile(dir, "old", "cold-prompt.md", []byte(prompt)); err != nil {
		t.Fatal(err)
	}
	return transcriptAt(t, dir, 240_000, time.Now().Add(-10*time.Minute))
}

func promptFiles(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, ".wipnote", "sessions", "old", "cold-prompt*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestClaimHeldPrompt_OnlyOneLaunchGetsIt(t *testing.T) {
	dir := usageTestProject(t)
	transcript := heldIn(t, dir, "keep going")
	var wg sync.WaitGroup
	got := make([]PromptClaim, 8)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = ClaimHeldPrompt(dir, "old", transcript) }()
	}
	wg.Wait()
	n := 0
	for _, c := range got {
		if c.Text != "" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d launches got the prompt, want 1", n)
	}
	if st := ColdResumeStatus(dir, "old", transcript, time.Now()); st.Prompt != "" {
		t.Errorf("a claimed prompt is still offered: %q", st.Prompt)
	}
}

func TestClaimHeldPrompt_RestoreGivesItBack(t *testing.T) {
	dir := usageTestProject(t)
	transcript := heldIn(t, dir, "keep going")
	c := ClaimHeldPrompt(dir, "old", transcript)
	if left := c.Restore(); left != "" {
		t.Errorf("restore left %q behind", left)
	}
	if st := ColdResumeStatus(dir, "old", transcript, time.Now()); st.Prompt != "keep going" {
		t.Errorf("after a failed launch the prompt is %q", st.Prompt)
	}
	if m := promptFiles(t, dir); len(m) != 1 {
		t.Errorf("files = %q, want only the held prompt", m)
	}
}

func TestClaimHeldPrompt_RestoreNeverOverwritesANewerPrompt(t *testing.T) {
	dir := usageTestProject(t)
	c := ClaimHeldPrompt(dir, "old", heldIn(t, dir, "keep going"))
	if err := writeSessionFile(dir, "old", "cold-prompt.md", []byte("a newer one")); err != nil {
		t.Fatal(err)
	}
	left := c.Restore()
	if data, err := os.ReadFile(left); err != nil || string(data) != "keep going" {
		t.Errorf("the claimed text at %q = %q, %v", left, data, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".wipnote", "sessions", "old", "cold-prompt.md"))
	if err != nil || string(data) != "a newer one" {
		t.Errorf("held prompt = %q, %v, want the newer one", data, err)
	}
}

// A launcher killed before its session started: the text stays on disk, and
// nothing sends it again by itself.
func TestClaimHeldPrompt_KilledLaunchLeavesTheFile(t *testing.T) {
	dir := usageTestProject(t)
	transcript := heldIn(t, dir, "keep going")
	ClaimHeldPrompt(dir, "old", transcript)
	if st := ColdResumeStatus(dir, "old", transcript, time.Now()); st.Prompt != "" {
		t.Errorf("a claimed prompt is offered again: %q", st.Prompt)
	}
	if again := ClaimHeldPrompt(dir, "old", transcript); again.Text != "" {
		t.Errorf("a claimed prompt is sent again: %q", again.Text)
	}
	m := promptFiles(t, dir)
	if len(m) != 1 {
		t.Fatalf("files = %q, want the claimed file", m)
	}
	if data, err := os.ReadFile(m[0]); err != nil || string(data) != "keep going" {
		t.Errorf("claimed file = %q, %v", data, err)
	}
}

// --fresh-start takes only the prompt it returns.
func TestManualFreshStart_KeepsAPromptItDoesNotReturn(t *testing.T) {
	dir := readyProject(t, "old")
	transcript := heldIn(t, dir, "keep going")
	if st := ManualFreshStart(dir, "old", "", time.Now(), false); st.Prompt != "" || len(promptFiles(t, dir)) != 1 {
		t.Errorf("no transcript: prompt %q, files %q", st.Prompt, promptFiles(t, dir))
	}
	st := FreshStartHandoff(dir, "old", transcript, time.Now())
	if err := writeSessionFile(dir, "old", "cold-prompt.md", []byte("a newer one")); err != nil {
		t.Fatal(err)
	}
	DropReturnedPrompt(dir, st)
	if len(promptFiles(t, dir)) != 1 {
		t.Error("a newer prompt was dropped for the one returned")
	}
	if st := ManualFreshStart(dir, "old", transcript, time.Now(), false); st.Prompt != "a newer one" || len(promptFiles(t, dir)) != 0 {
		t.Errorf("returned prompt %q must be taken, files %q", st.Prompt, promptFiles(t, dir))
	}
}

func TestClaimHeldPrompt_UnknownAgeIsReportedNotLost(t *testing.T) {
	dir := usageTestProject(t)
	heldIn(t, dir, "keep going")
	c := ClaimHeldPrompt(dir, "old", "")
	if c.Text != "" || !strings.HasSuffix(c.Unsent, filepath.Join("old", "cold-prompt.md")) {
		t.Fatalf("claim = %+v, want the unsent prompt's path", c)
	}
	// The new session says so, and the file stays.
	t.Setenv("WIPNOTE_HANDOFF_PROMPT", c.File)
	if got := startupFrom(t, dir, "new", "old"); !strings.Contains(got, c.Unsent) || !strings.Contains(got, "not sent") {
		t.Errorf("the new session does not name the unsent prompt: %q", got)
	}
	if len(promptFiles(t, dir)) != 1 {
		t.Errorf("files = %q, want the held prompt kept", promptFiles(t, dir))
	}
}

func TestClaimHeldPrompt_AnsweredPromptIsLeftAlone(t *testing.T) {
	dir := usageTestProject(t)
	heldIn(t, dir, "keep going")
	later := transcriptAt(t, t.TempDir(), 240_000, time.Now().Add(time.Minute))
	if c := ClaimHeldPrompt(dir, "old", later); c.Text != "" || c.Unsent != "" || c.File != "" {
		t.Errorf("a prompt from an earlier gap was claimed: %+v", c)
	}
}

func TestSessionStart_DeletesOnlyTheClaimedPrompt(t *testing.T) {
	dir := usageTestProject(t)
	transcript := heldIn(t, dir, "keep going")
	// No claim: the launcher sent nothing, so nothing is deleted.
	startupFrom(t, dir, "new1", "old")
	if len(promptFiles(t, dir)) != 1 {
		t.Fatal("a prompt that was never sent was deleted")
	}
	c := ClaimHeldPrompt(dir, "old", transcript)
	if err := writeSessionFile(dir, "old", "cold-prompt.md", []byte("a newer one")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"handoff.md", "../old/handoff.md", "cold-prompt.md", "cold-prompt.claimed-x/../handoff.md", ".."} {
		t.Setenv("WIPNOTE_HANDOFF_PROMPT", bad)
		startupFrom(t, dir, "new2", "old")
	}
	if _, err := os.Stat(filepath.Join(dir, ".wipnote", "sessions", "old", "handoff.md")); err != nil {
		t.Errorf("a file that is no claim was deleted: %v", err)
	}
	if len(promptFiles(t, dir)) != 2 {
		t.Fatalf("files = %q, want the claim and the newer prompt", promptFiles(t, dir))
	}
	t.Setenv("WIPNOTE_HANDOFF_PROMPT", c.File)
	startupFrom(t, dir, "new3", "old")
	if m := promptFiles(t, dir); len(m) != 1 || filepath.Base(m[0]) != "cold-prompt.md" {
		t.Errorf("files = %q, want only the newer prompt", m)
	}
}
