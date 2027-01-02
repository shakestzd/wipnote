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

func TestScan_ImageResultsApartFromText(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ts := now.Format(time.RFC3339Nano)
	writeLines(t, filepath.Join(root, "-proj", "s.jsonl"),
		`{"type":"assistant","timestamp":"`+ts+`","message":{"id":"a","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/a.png"}},{"type":"tool_use","id":"t2","name":"Shot","input":{}}],"usage":{"input_tokens":5}}}`,
		`{"type":"user","timestamp":"`+ts+`","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAABBBB"}}]}]}}`,
		`{"type":"user","timestamp":"`+ts+`","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"12345"},{"type":"image","source":{"type":"base64","data":"CCCC"}}]}]}}`,
	)
	agg, err := Scan(ScanOptions{Root: root, Since: now.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	r := agg.Report(now.Add(-time.Hour), 10)
	if len(r.Tools) != 1 || r.Tools[0].Tool != "Shot" || r.Tools[0].Chars != 5 || r.Tools[0].Count != 1 {
		t.Errorf("text = %+v, want only the 5 characters of Shot", r.Tools)
	}
	want := []ImageRow{{Tool: "Read", Images: 1, EncodedChars: 8}, {Tool: "Shot", Images: 1, EncodedChars: 4}}
	if fmt.Sprint(r.Images) != fmt.Sprint(want) {
		t.Errorf("images = %+v, want %+v", r.Images, want)
	}
	for _, b := range r.Biggest {
		if b.Chars > 5 {
			t.Errorf("an image is listed as a big text output: %+v", b)
		}
	}
}

func TestScan_ReportsWhatItCannotRead(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	p := filepath.Join(root, "-proj", "s.jsonl")
	writeLines(t, p, assistantLine("a", now, 10, 0, 0, 0, 0, false), `{"type":"assistant","message":{"usa`, assistantLine("b", now, 10, 0, 0, 0, 0, false))
	agg, err := Scan(ScanOptions{Root: root, Since: now.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	r := agg.Report(now.Add(-time.Hour), 10)
	if r.Calls != 2 || len(r.Unreadable) != 1 || r.Unreadable[0].Path != p || r.Unreadable[0].Line != 2 {
		t.Errorf("calls=%d unreadable=%+v", r.Calls, r.Unreadable)
	}
	agg, err = Scan(ScanOptions{Root: filepath.Join(root, "none")})
	if err != nil || len(agg.Report(now, 1).Unreadable) != 0 {
		t.Errorf("no transcripts yet is no problem: %v", err)
	}
}
