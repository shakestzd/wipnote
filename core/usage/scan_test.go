package usage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestScan_SharesSubagentsRebuildsAndToolOutput(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	t0 := now.Add(-2 * time.Hour)
	main := filepath.Join(root, "-proj", "sess1.jsonl")
	writeLines(t, main,
		// Call 1 writes the cache; a Bash tool result follows.
		`{"type":"assistant","timestamp":"`+t0.UTC().Format(time.RFC3339Nano)+`","message":{"id":"a1","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{}}],"usage":{"input_tokens":0,"cache_read_input_tokens":0,"cache_creation":{"ephemeral_5m_input_tokens":100000},"output_tokens":0}}}`,
		fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"%s"}]}}`, t0.UTC().Format(time.RFC3339Nano), "0123456789"),
		// Call 2, 30 minutes later: the 5-minute cache expired, the context is rewritten.
		assistantLine("a2", t0.Add(30*time.Minute), 0, 0, 100000, 0, 0, false),
		// Call 3, a warm read.
		assistantLine("a3", t0.Add(31*time.Minute), 0, 100000, 0, 0, 0, false),
	)
	sub := filepath.Join(root, "-proj", "sess1", "subagents", "agent-x.jsonl")
	writeLines(t, sub, assistantLine("s1", t0.Add(time.Minute), 1000, 0, 0, 0, 0, false))
	old := filepath.Join(root, "-proj", "sess0.jsonl")
	writeLines(t, old, assistantLine("o1", now.Add(-40*24*time.Hour), 1_000_000, 0, 0, 0, 0, false))

	agg, err := Scan(ScanOptions{Root: root, Since: now.Add(-24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	r := agg.Report(now.Add(-24*time.Hour), 10)
	wantTotal := 125000.0 + 125000 + 10000 + 1000
	if r.TotalUnits != wantTotal {
		t.Errorf("total = %v, want %v", r.TotalUnits, wantTotal)
	}
	if r.Sessions != 1 || r.Calls != 4 {
		t.Errorf("sessions=%d calls=%d; the subagent belongs to sess1 and old calls are out", r.Sessions, r.Calls)
	}
	if r.IdleRebuilds != 1 {
		t.Errorf("idle rebuilds = %d, want 1", r.IdleRebuilds)
	}
	if got, want := r.SubagentShare, 1000/wantTotal; got < want-1e-9 || got > want+1e-9 {
		t.Errorf("subagent share = %v", got)
	}
	if len(r.Tools) != 1 || r.Tools[0].Tool != "Bash" || r.Tools[0].Chars != 10 {
		t.Errorf("tools = %+v", r.Tools)
	}
	if r.TopSessions[0].ID != "sess1" || r.TopSessions[0].PeakContext != 100000 {
		t.Errorf("top = %+v", r.TopSessions[0])
	}
}
