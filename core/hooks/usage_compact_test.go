package hooks

import (
	"os"
	"strings"
	"testing"
	"time"
)

// After a compaction the last call describes a context that is gone.
func TestUsageColdBlock_UsesSizeAfterCompaction(t *testing.T) {
	for name, meta := range map[string]string{
		"known size":   `{"trigger":"auto","preTokens":224175,"postTokens":30098}`,
		"unknown size": `{"trigger":"auto","preTokens":224175}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := usageTestProject(t)
			t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
			t.Setenv(DelegateRunEnv, "")
			path := transcriptAt(t, dir, 223_000, time.Now().Add(-10*time.Minute))
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(`{"type":"system","subtype":"compact_boundary","isSidechain":false,"compactMetadata":` + meta + "}\n")
			if cerr := f.Close(); err != nil || cerr != nil {
				t.Fatal(err, cerr)
			}
			ev := &CloudEvent{SessionID: "s1", Prompt: "keep going", TranscriptPath: path}
			if r := usageColdBlock(ev, dir, "s1", time.Now()); r != "" {
				t.Errorf("held after compaction: %q", r)
			}
			if st := ColdResumeStatus(dir, "s1", path, time.Now()); st.FreshStart || !st.Cold {
				t.Errorf("status after compaction: %+v", st)
			}
		})
	}
}

// A fresh start that was asked for needs its handoff even when the size is unknown.
func TestFreshStartHandoff_UnknownSizeAfterCompaction(t *testing.T) {
	dir := readyProject(t, "s1")
	path := transcriptAt(t, dir, 223_000, time.Now().Add(-10*time.Minute))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"auto"}}` + "\n")
	if cerr := f.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	st := FreshStartHandoff(dir, "s1", path, time.Now())
	if st.Handoff == "" {
		t.Fatal("no handoff written")
	}
	body, err := os.ReadFile(st.Handoff)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "# Handoff from session s1") || strings.Contains(string(body), "tokens of context") {
		t.Errorf("handoff claims a size it does not know:\n%s", body)
	}
	if st := FreshStartHandoff(dir, "s2", "", time.Now()); st.Handoff != "" {
		t.Errorf("handoff written without a last call: %+v", st)
	}
}

func TestRenderUsageHandoff_SaysAKnownSize(t *testing.T) {
	if body := renderUsageHandoff(usageTestProject(t), "s1", "", "", 30_000); !strings.Contains(body, "at 30k tokens of context") {
		t.Errorf("size missing:\n%s", body)
	}
}
