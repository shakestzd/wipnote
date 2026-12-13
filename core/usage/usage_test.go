package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// assistantLine is a transcript line for one API call.
func assistantLine(id string, ts time.Time, input, read, w5m, w1h, out int64, sidechain bool) string {
	return fmt.Sprintf(`{"type":"assistant","isSidechain":%v,"timestamp":%q,"message":{"id":%q,"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"cache_creation":{"ephemeral_5m_input_tokens":%d,"ephemeral_1h_input_tokens":%d},"output_tokens":%d}}}`,
		sidechain, ts.UTC().Format(time.RFC3339Nano), id, input, read, w5m+w1h, w5m, w1h, out)
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		fmt.Fprintln(f, l)
	}
}

func TestCallUnitsAndContext(t *testing.T) {
	c, ok := ParseCall([]byte(assistantLine("m1", time.Now(), 10, 1000, 100, 200, 20, false)))
	if !ok {
		t.Fatal("not parsed")
	}
	if c.Context() != 1310 {
		t.Errorf("context = %d", c.Context())
	}
	if want := 10 + 100 + 125 + 400 + 100.0; c.Units() != want {
		t.Errorf("units = %v, want %v", c.Units(), want)
	}
}

func TestTTL_FiveMinuteAndOneHour(t *testing.T) {
	if !ColdAfter(6*time.Minute, false) || ColdAfter(4*time.Minute, false) {
		t.Error("5-minute cache: cold after 5 min, warm before")
	}
	if ColdAfter(50*time.Minute, true) || !ColdAfter(61*time.Minute, true) {
		t.Error("1-hour cache: warm at 50 min, cold after 60")
	}
	if RewriteUnits(1000, true) != 2000 || RewriteUnits(1000, false) != 1250 {
		t.Error("rewrite price")
	}
}

func TestTail_LastMainChainCallAndOneHourFlag(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	now := time.Now()
	writeLines(t, p,
		assistantLine("m1", now.Add(-3*time.Minute), 1, 1000, 0, 5000, 10, false),
		`{"type":"user","message":{"content":"hi"}}`,
		assistantLine("m2", now.Add(-2*time.Minute), 1, 9000, 10, 0, 10, false),
		assistantLine("m2", now.Add(-2*time.Minute), 1, 9000, 10, 0, 10, false), // same call, second block
		assistantLine("side", now.Add(-time.Minute), 1, 99, 0, 0, 1, true),
	)
	st, err := Tail(p, DefaultTailBudget)
	if err != nil || !st.Found {
		t.Fatalf("tail: %v %+v", err, st)
	}
	if st.Last.ID != "m2" || st.Context() != 9011 {
		t.Errorf("last = %+v", st.Last)
	}
	if !st.OneHour {
		t.Error("a recent 1-hour write must set OneHour")
	}
}

func TestTail_TimeBoundedOnLargeTranscript(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	// 1 GB of history, sparse so the test is cheap, then one recent call.
	if err := f.Truncate(1 << 30); err != nil {
		t.Skipf("sparse file: %v", err)
	}
	f.Close()
	writeLines(t, p, "", assistantLine("last", time.Now(), 1, 240_000, 0, 0, 5, false))

	start := time.Now()
	st, err := Tail(p, DefaultTailBudget)
	if took := time.Since(start); took > time.Second {
		t.Errorf("tail took %v on a 1 GB transcript", took)
	}
	if err != nil || !st.Found || st.Last.ID != "last" {
		t.Fatalf("tail: %v %+v", err, st)
	}

	// With no call in reach, it gives up within budget instead of reading 1 GB.
	q := filepath.Join(t.TempDir(), "nocall.jsonl")
	g, _ := os.Create(q)
	_ = g.Truncate(1 << 30)
	g.Close()
	start = time.Now()
	st, _ = Tail(q, TailBudget{MaxBytes: 64 << 20, Deadline: 100 * time.Millisecond, Calls: 1})
	if took := time.Since(start); took > time.Second {
		t.Errorf("fruitless tail took %v", took)
	}
	if st.Found || !st.Partial {
		t.Errorf("want partial, not found: %+v", st)
	}
}

func TestIsSubagentTranscript(t *testing.T) {
	if !IsSubagentTranscript("/h/.claude/projects/p/abc/subagents/agent-1.jsonl") {
		t.Error("subagent path not recognised")
	}
	if IsSubagentTranscript("/h/.claude/projects/p/abc.jsonl") {
		t.Error("main transcript taken for a subagent")
	}
}

func TestSessionUsage_AdvanceIsIncrementalAndAttributes(t *testing.T) {
	store := t.TempDir()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	now := time.Now()
	writeLines(t, p, assistantLine("m1", now, 100, 0, 0, 0, 0, false))
	su := LoadSession(store, "s1")
	if err := su.Advance(p, "feat-a", 1<<20, time.Second); err != nil {
		t.Fatal(err)
	}
	_ = su.Save(store)
	// The same call's second block lands after the first update: no double count.
	writeLines(t, p, assistantLine("m1", now, 100, 0, 0, 0, 0, false), assistantLine("m2", now, 50, 0, 0, 0, 0, false))
	su = LoadSession(store, "s1")
	_ = su.Advance(p, "feat-b", 1<<20, time.Second)
	_ = su.Save(store)
	got := LoadSession(store, "s1")
	if got.Calls != 2 || got.Units != 150 {
		t.Errorf("calls=%d units=%v, want 2 and 150", got.Calls, got.Units)
	}
	if got.ByItem["feat-a"] != 100 || got.ByItem["feat-b"] != 50 {
		t.Errorf("by item = %v", got.ByItem)
	}
	if all := LoadAllSessions(store); len(all) != 1 {
		t.Errorf("sessions = %d", len(all))
	}
}

func TestReadLimit_OnlyAboveThreshold(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ReadLimitBytes = 1000
	dir := t.TempDir()
	small, big := filepath.Join(dir, "small.txt"), filepath.Join(dir, "big.txt")
	_ = os.WriteFile(small, []byte(strings.Repeat("a\n", 100)), 0o644)
	_ = os.WriteFile(big, []byte(strings.Repeat("a\n", 5000)), 0o644)

	if _, _, ok := ReadLimit(map[string]any{"file_path": small}, cfg); ok {
		t.Error("small file got a limit")
	}
	upd, note, ok := ReadLimit(map[string]any{"file_path": big, "extra": "kept"}, cfg)
	if !ok || upd["limit"] != cfg.ReadLimitLines || upd["extra"] != "kept" || upd["file_path"] != big {
		t.Fatalf("big file: ok=%v input=%v", ok, upd)
	}
	if !strings.Contains(note, "offset") || strings.Count(note, "\n") != 0 {
		t.Errorf("note must be one line on how to read further: %q", note)
	}
	if _, _, ok := ReadLimit(map[string]any{"file_path": big, "offset": 10}, cfg); ok {
		t.Error("a read with an offset was changed")
	}
	if _, _, ok := ReadLimit(map[string]any{"file_path": big, "limit": 10}, cfg); ok {
		t.Error("a read with a limit was changed")
	}
	cfg.ReadLimit = false
	if _, _, ok := ReadLimit(map[string]any{"file_path": big}, cfg); ok {
		t.Error("switched-off lever acted")
	}
}

func TestClipToolOutput_KeepsShape(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("y", 5000)

	s := ClipToolOutput(json.RawMessage(fmt.Sprintf("%q", long)), 1000, dir)
	if str, ok := s.Output.(string); !s.Clipped || !ok || len(str) > 1400 {
		t.Fatalf("string result: %+v", s)
	}
	if full, _ := os.ReadFile(s.Path); !strings.Contains(string(full), long) {
		t.Error("full result not saved")
	}

	blocks := fmt.Sprintf(`[{"type":"text","text":%q},{"type":"image","source":{"data":"AAA"}}]`, long)
	b := ClipToolOutput(json.RawMessage(blocks), 1000, dir)
	list, ok := b.Output.([]any)
	if !b.Clipped || !ok || len(list) != 2 || list[1].(map[string]any)["type"] != "image" {
		t.Fatalf("block result: %+v", b)
	}

	obj := fmt.Sprintf(`{"content":[{"type":"text","text":%q}],"isError":false}`, long)
	o := ClipToolOutput(json.RawMessage(obj), 1000, dir)
	m, ok := o.Output.(map[string]any)
	if !o.Clipped || !ok || m["isError"] != false {
		t.Fatalf("object result: %+v", o)
	}

	if small := ClipToolOutput(json.RawMessage(`"short"`), 1000, dir); small.Clipped || small.TooBig {
		t.Error("small result touched")
	}
}

func TestSegment_FormatAndColour(t *testing.T) {
	cfg := DefaultConfig()
	now := time.Unix(1_000_000, 0)
	st := LiveState{Context: 312_000, Known: true, CacheKnown: true, Warm: true, ExpiresAt: now.Add(41 * time.Minute)}
	got := Segment(cfg, st, 4_200_000, false, now)
	want := ansiAmber + "ctx 312k · ~31k/call · cache 41m · 4.2M this session" + ansiReset
	if got != want {
		t.Errorf("segment = %q, want %q", got, want)
	}
	st.Context = 120_000
	if s := Segment(cfg, st, -1, false, now); strings.Contains(s, "\033") || strings.Contains(s, "session") {
		t.Errorf("under amber: %q", s)
	}
	st.Context, st.Warm = 600_000, false
	if s := Segment(cfg, st, 1, false, now); !strings.HasPrefix(s, ansiRed) || !strings.Contains(s, "cache cold") || !strings.Contains(s, "(cold)") {
		t.Errorf("red/cold: %q", s)
	}
	cfg.Statusline = false
	if Segment(cfg, st, 1, false, now) != "" {
		t.Error("switched-off segment rendered")
	}
}

func TestParseStatusInput(t *testing.T) {
	in := `{"session_id":"s","transcript_path":"/t.jsonl","context_window":{"current_usage":{"input_tokens":10,"cache_creation_input_tokens":20,"cache_read_input_tokens":300}},"prompt_cache":{"warm":true,"ttl":"1h","expires_at":1738429200}}`
	st := ParseStatusInput([]byte(in))
	if st.SessionID != "s" || st.Context != 330 || !st.Warm || !st.OneHour || st.ExpiresAt.Unix() != 1738429200 {
		t.Errorf("parsed = %+v", st)
	}
}

func TestConfig_KillSwitchAndLayering(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	proj := t.TempDir()
	_ = os.MkdirAll(filepath.Join(proj, ".wipnote"), 0o755)
	_ = os.WriteFile(filepath.Join(proj, ".wipnote", "config.json"), []byte(`{"usage":{"clip_bash":false,"clip_max_lines":-3}}`), 0o644)
	cfg := LoadConfig(proj)
	if cfg.ClipBash || !cfg.ReadLimit || cfg.ClipMaxLines != DefaultConfig().ClipMaxLines {
		t.Errorf("layered config = %+v", cfg)
	}
	t.Setenv(KillSwitchEnv, "off")
	cfg = LoadConfig(proj)
	if cfg.Statusline || cfg.ReadLimit || cfg.Handoff || cfg.ColdResume || cfg.DelegateHint || cfg.ClipMCP {
		t.Error("kill switch left a lever on")
	}
}

func TestHandoffLevel(t *testing.T) {
	th := []int{250_000, 500_000}
	for ctx, want := range map[int64]int{100_000: -1, 250_000: 0, 499_999: 0, 500_000: 1, 900_000: 1} {
		if got := HandoffLevel(ctx, th); got != want {
			t.Errorf("HandoffLevel(%d) = %d, want %d", ctx, got, want)
		}
	}
}
