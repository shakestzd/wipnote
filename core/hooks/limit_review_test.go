package hooks

// Regressions from the review of the first limit warning commit (feat-033fec2e).

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func accountMeter(kind string) HotLimit {
	return HotLimit{Kind: kind, Percent: 80, ResetsAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
}

func TestLimitAdvisorySurvivesTheContextCap(t *testing.T) {
	dir, _ := limitProject(t, fableMeter())
	switchModel(t, dir, "claude-fable-5-2")
	st := editState(dir, "Edit", filepath.Join(dir, "main.go"))
	st.researchAdvice = []string{strings.Repeat("r", 900)}
	adviceFor(t, st)
	result, err := st.recordAndAllow()
	if err != nil {
		t.Fatal(err)
	}
	var wire bytes.Buffer
	if err := emitClaudeResponseForEvent(&wire, "PreToolUse", result); err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Hook struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(wire.Bytes(), &resp); err != nil {
		t.Fatalf("%q: %v", wire.String(), err)
	}
	got := resp.Hook.Context
	if !strings.HasPrefix(got, "Limit advisory: weekly Fable") || !strings.Contains(got, "or `--harness codex`.\n") {
		t.Fatalf("serialized context: %q", got)
	}
}

func TestSessionModelIsNeverReadHalfWritten(t *testing.T) {
	dir, _ := limitProject(t)
	recordSessionModel(dir, limitSess, "claude-fable-5-2")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 2000 {
			recordSessionModel(dir, limitSess, "claude-fable-5-2")
		}
	}()
	for {
		select {
		case <-done:
			return
		default:
		}
		if got := SessionModel(dir, limitSess); got != "claude-fable-5-2" {
			<-done
			t.Fatalf("read %q during a write", got)
		}
	}
}

func TestLimitAdvisoryIsGivenOnceToConcurrentEdits(t *testing.T) {
	dir, f := limitProject(t, fableMeter())
	switchModel(t, dir, "claude-fable-5-2")
	const edits = 20
	for round := range 2 { // the second round claims over an expired throttle
		var read, wg sync.WaitGroup
		read.Add(edits)
		// Every edit passes the freshness check before any claims the throttle.
		Limits.Hot = func(string, time.Time) []HotLimit { read.Done(); read.Wait(); return f.meters }
		advised := make(chan string, edits)
		for range edits {
			wg.Add(1)
			go func() {
				defer wg.Done()
				st := editState(dir, "Edit", filepath.Join(dir, "main.go"))
				guardLimitAdvisory(st)
				advised <- st.limitAdvisory
			}()
		}
		wg.Wait()
		close(advised)
		count := 0
		for a := range advised {
			if a != "" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("round %d: %d advisories, want 1", round, count)
		}
		f.now = f.now.Add(11 * time.Minute)
	}
}

func TestLimitAdvisoryAvoidsClaudeWorkersWhenAnAccountLimitIsHot(t *testing.T) {
	for _, kind := range []string{"weekly_all", "five_hour"} {
		dir, _ := limitProject(t, accountMeter(kind), fableMeter())
		switchModel(t, dir, "claude-fable-5-2")
		got := adviceFor(t, editState(dir, "Edit", filepath.Join(dir, "main.go")))
		want := "Limit advisory: weekly Fable is at 74% and this session runs claude-fable-5-2. " +
			"Delegate this edit to `--harness codex` or `--harness antigravity`."
		if got != want {
			t.Errorf("%s: got %q\nwant %q", kind, got, want)
		}
	}
}
