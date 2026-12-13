package main

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// statuslineInputWait bounds how long the status line waits for Claude Code's
// JSON on stdin. A harness that never closes stdin must not hang it.
const statuslineInputWait = 200 * time.Millisecond

// readStatuslineInput returns the JSON piped to the status line, or nil when
// stdin is a terminal or nothing arrives in time.
func readStatuslineInput() []byte {
	fi, err := os.Stdin.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return nil
	}
	ch := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		ch <- data
	}()
	select {
	case data := <-ch:
		return data
	case <-time.After(statuslineInputWait):
		return nil
	}
}

// statuslineUsageSegment is the usage monitor on the status line, which costs
// no context: current context, cost per call, cache state and the session's
// units. It also records the session's units, attributing new calls to the
// active work item, so `wipnote usage --item` and lineage can read them.
func statuslineUsageSegment(dir string, input []byte, sessionID, featureID string) string {
	projectDir := ""
	if dir != "" {
		projectDir = filepath.Dir(dir)
	}
	cfg := usage.LoadConfig(projectDir)
	if !cfg.Statusline || len(input) == 0 {
		return ""
	}
	st := usage.ParseStatusInput(input)
	if st.Transcript == "" || usage.IsSubagentTranscript(st.Transcript) {
		return usage.Segment(cfg, st, -1, false, time.Now())
	}
	now := time.Now()
	if !st.Known || !st.CacheKnown {
		if tail, err := usage.Tail(st.Transcript, usage.DefaultTailBudget); err == nil {
			st.FillFromTail(tail, now)
		}
	}
	if dir == "" || sessionID == "" {
		return usage.Segment(cfg, st, -1, false, now)
	}
	su := usage.LoadSession(dir, sessionID)
	units := -1.0
	if su.Advance(st.Transcript, featureID, 32<<20, 120*time.Millisecond) == nil {
		_ = su.Save(dir)
		units = su.Units
	}
	return usage.Segment(cfg, st, units, su.CatchingUp, now)
}

func joinStatusline(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " · " + b
}
