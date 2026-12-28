package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
)

func TestUsageCold_FindsTranscriptAndReportsJSON(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("WIPNOTE_USAGE_GUARD", "")
	sid := "0b1c2d3e-aaaa-bbbb-cccc-111122223333"
	p := filepath.Join(root, "projects", "-home-me-proj", sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-20 * time.Minute).UTC().Format(time.RFC3339Nano)
	line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"m1","usage":{"input_tokens":0,"cache_read_input_tokens":200000,"output_tokens":1}}}`+"\n", ts)
	if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findTranscript(filepath.Join(root, "projects"), sid); got != p {
		t.Fatalf("findTranscript = %q, want %q", got, p)
	}
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := runUsageCold(&out, usageColdOpts{session: sid, jsonOut: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var st hooks.ColdStatus
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("json: %v: %s", err, out.String())
	}
	if !st.Cold || !st.FreshStart || st.Context != 200_000 {
		t.Errorf("status: %+v", st)
	}
}

func TestPrintColdStatus_UnknownSize(t *testing.T) {
	for ctx, want := range map[int64]string{
		0:      "cache cold, context size unknown\n",
		30_000: "cache cold, context 30k tokens: below the fresh-start threshold\n",
	} {
		var out bytes.Buffer
		printColdStatus(&out, hooks.ColdStatus{Cold: true, Context: ctx})
		if out.String() != want {
			t.Errorf("context %d: got %q, want %q", ctx, out.String(), want)
		}
	}
}
