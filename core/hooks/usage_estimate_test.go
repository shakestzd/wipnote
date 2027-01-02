package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// measureFresh records n fresh sessions whose first call cost 61,000 units.
func measureFresh(t *testing.T, dir string, n int) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	folder := filepath.Join(root, "projects", "-p")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).UTC()
	for i := range n {
		id := fmt.Sprintf("fresh%d", i)
		line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"m","usage":{"input_tokens":61000}}}`+"\n", at.Format(time.RFC3339))
		if err := os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := appendHandoffRecord(dir, handoffRecord{Session: "earlier", Consumed: id, Time: at}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNotices_ShowTheMeasuredFirstCall(t *testing.T) {
	for n, want := range map[int]string{
		usage.MinSample:     "~61k units (measured median of 10 fresh sessions)",
		usage.MinSample - 1: "~38k units (configured estimate)",
	} {
		dir, e := switchEvent(t, "")
		measureFresh(t, dir, n)
		if got := thresholdStop(t, e).SystemMessage; !strings.Contains(got, want) {
			t.Errorf("%d measured: the threshold notice says %q, want %q", n, got, want)
		}
		e.TranscriptPath = transcriptAt(t, t.TempDir(), 260_000, time.Now().Add(-2*time.Hour))
		if got := switchPrompt(t, e).Reason; !strings.Contains(got, want) {
			t.Errorf("%d measured: the cold notice says %q, want %q", n, got, want)
		}
		st := ColdResumeStatus(dir, e.SessionID, e.TranscriptPath, time.Now())
		words := strings.FieldsFunc(want, func(r rune) bool { return strings.ContainsRune(" ()", r) })
		if short := "fresh start " + words[0] + " (" + words[2] + ")"; !strings.HasSuffix(st.Label, short) {
			t.Errorf("%d measured: the band says %q, want %s", n, st.Label, short)
		}
	}
}

// Every transcript of an earlier fresh session is a folder here. Opening one
// leaves an error in the debug log.
func TestPromptThatShowsNoEstimateOpensNoOtherTranscript(t *testing.T) {
	for name, c := range map[string]struct {
		context  int64
		age      time.Duration
		decision string
		opens    bool
	}{
		"warm and small":            {40_000, time.Second, "", false},
		"warm and over a threshold": {260_000, time.Second, "block", false},
		"cold: the notice shows it": {260_000, 2 * time.Hour, "block", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			measureFresh(t, dir, usage.MinSample)
			folder := filepath.Join(usage.DefaultProjectsRoot(), "-p")
			for i := range usage.MinSample {
				path := filepath.Join(folder, fmt.Sprintf("fresh%d.jsonl", i))
				if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o755)); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv(debugLogEnv, "1")
			t.Setenv("WIPNOTE_PROJECT_DIR", dir) // where the debug log goes
			e.TranscriptPath = transcriptAt(t, t.TempDir(), c.context, time.Now().Add(-c.age))
			if r := switchPrompt(t, e); r.Decision != c.decision {
				t.Fatalf("%+v", r)
			}
			log, _ := os.ReadFile(filepath.Join(dir, ".wipnote", "debug.log"))
			if got := strings.Contains(string(log), filepath.Join(folder, "fresh")); got != c.opens {
				t.Errorf("opened another transcript: %v, want %v\n%s", got, c.opens, log)
			}
		})
	}
}

// The band asks twice a minute. Who asks for the estimate measures and saves
// it, so a warm session must leave no saved value.
func TestBandOfAWarmSessionAsksForNoEstimate(t *testing.T) {
	for name, c := range map[string]struct {
		age  time.Duration
		asks bool
	}{"warm": {time.Second, false}, "cold": {2 * time.Hour, true}} {
		t.Run(name, func(t *testing.T) {
			dir, e := switchEvent(t, "")
			measureFresh(t, dir, usage.MinSample)
			now := time.Now()
			st := ColdResumeStatus(dir, e.SessionID, transcriptAt(t, t.TempDir(), 260_000, now.Add(-c.age)), now)
			if st.Context != 260_000 || st.FreshStart != c.asks || (st.Label != "") != c.asks || (st.FreshCost != 0) != c.asks {
				t.Errorf("status = %+v", st)
			}
			_, err := os.Stat(filepath.Join(dir, ".wipnote", "usage", "fresh-estimate.jsonl"))
			if saved := err == nil; saved != c.asks {
				t.Errorf("asked for the estimate: %v, want %v", saved, c.asks)
			}
		})
	}
}
