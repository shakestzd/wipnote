package usage

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTail_ContextAfterCompaction(t *testing.T) {
	const (
		seen    = `{"type":"system","subtype":"compact_boundary","isSidechain":false,"timestamp":"2026-12-28T01:12:28.121Z","compactMetadata":{"trigger":"auto","preTokens":224175,"postTokens":30098}}`
		noPost  = `{"type":"system","subtype":"compact_boundary","isSidechain":false,"compactMetadata":{"trigger":"auto","preTokens":224175}}`
		sideway = `{"type":"system","subtype":"compact_boundary","isSidechain":true,"compactMetadata":{"postTokens":30098}}`
	)
	at := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	call := func(id string) string { return assistantLine(id, at, 0, 223_000, 0, 0, 10, false) }
	for _, tc := range []struct {
		name  string
		lines []string
		want  int64
	}{
		{"newer than the call", []string{call("m1"), seen}, 30098},
		{"no postTokens is unknown", []string{call("m1"), noPost}, 0},
		{"newest of two wins", []string{call("m1"), seen, noPost}, 0},
		{"older than the call", []string{strings.Replace(seen, "T01:12", "T00:12", 1), call("m1")}, 223_000},
		{"sidechain", []string{call("m1"), sideway}, 223_000},
		{"quoted in a message", []string{call("m1"), `{"type":"user","message":{"content":"\"compact_boundary\""}}`}, 223_000},
	} {
		p := filepath.Join(t.TempDir(), "s.jsonl")
		writeLines(t, p, tc.lines...)
		st, err := Tail(p, DefaultTailBudget)
		if err != nil || !st.Found {
			t.Fatalf("%s: tail: %v %+v", tc.name, err, st)
		}
		if st.Context() != tc.want {
			t.Errorf("%s: context = %d, want %d", tc.name, st.Context(), tc.want)
		}
		if !st.Last.Time.Equal(at) {
			t.Errorf("%s: last call time = %v, want %v", tc.name, st.Last.Time, at)
		}
		live := LiveState{}
		live.FillFromTail(st, at)
		if live.Known != (tc.want > 0) || live.Context != tc.want {
			t.Errorf("%s: status line context = %d known %v", tc.name, live.Context, live.Known)
		}
	}
}

// Claude Code may write the kept calls again after the boundary, unchanged.
func TestTail_KeptCallsAfterBoundary(t *testing.T) {
	at := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	const (
		boundary = `{"type":"system","subtype":"compact_boundary","isSidechain":false,"timestamp":"2026-12-28T01:12:28.121Z","compactMetadata":{"postTokens":30098}}`
		noTime   = `{"type":"system","subtype":"compact_boundary","isSidechain":false,"compactMetadata":{"postTokens":30098}}`
		summary  = `{"type":"user","isCompactSummary":true,"message":{"content":"summary"}}`
	)
	// The oldest kept call wrote to the 1-hour cache.
	kept := func(n int) []string {
		var out []string
		for i := range n {
			w1h := int64(0)
			if i == 0 {
				w1h = 1
			}
			out = append(out, assistantLine(fmt.Sprintf("k%d", i), at.Add(time.Duration(i)*time.Second), 0, 223_000-w1h, 0, w1h, 10, false))
		}
		return out
	}
	fresh := assistantLine("new", at.Add(time.Hour), 0, 41_000, 0, 0, 10, false)
	for _, tc := range []struct {
		name     string
		boundary string
		after    []string
		lastID   string
		want     int64
		oneHour  bool
	}{
		{"1 kept call", boundary, kept(1), "k0", 30098, true},
		{"20 kept calls", boundary, kept(20), "k19", 30098, false},
		{"new call after 1 kept", boundary, append(kept(1), fresh), "new", 41_000, true},
		{"new call after 20 kept", boundary, append(kept(20), fresh), "new", 41_000, false},
		{"no timestamp, call follows", noTime, kept(1), "k0", 223_000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "s.jsonl")
			writeLines(t, p, append([]string{tc.boundary, summary}, tc.after...)...)
			st, err := Tail(p, DefaultTailBudget)
			if err != nil || st.Last.ID != tc.lastID {
				t.Fatalf("tail: %v %+v", err, st)
			}
			if st.Context() != tc.want || st.OneHour != tc.oneHour || st.Partial {
				t.Errorf("context %d, want %d; OneHour %v, want %v; Partial %v", st.Context(), tc.want, st.OneHour, tc.oneHour, st.Partial)
			}
		})
	}
}

// Running out of budget while only a boundary is missing is not Partial.
func TestTail_BoundarySearchStaysInBudget(t *testing.T) {
	at := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
	p := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-28T02:00:00Z","compactMetadata":{"postTokens":30098}}`}
	for range 1024 {
		lines = append(lines, `{"type":"user","message":{"content":"`+strings.Repeat("x", 1024)+`"}}`)
	}
	writeLines(t, p, append(lines, assistantLine("m1", at, 0, 223_000, 0, 0, 10, false))...)
	for budget, want := range map[int64]int64{512 << 10: 223_000, 8 << 20: 30098} {
		st, err := Tail(p, TailBudget{MaxBytes: budget, Deadline: 10 * time.Second, Calls: 1})
		if err != nil || !st.Found || st.Partial || st.Context() != want {
			t.Errorf("budget %d: context %d, want %d: %v %+v", budget, st.Context(), want, err, st)
		}
	}
}
