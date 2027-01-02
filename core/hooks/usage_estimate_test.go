package hooks

import (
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
		if short := strings.Fields(want)[0]; !strings.HasSuffix(st.Label, "fresh start "+short) {
			t.Errorf("%d measured: the band says %q, want %s", n, st.Label, short)
		}
	}
}
