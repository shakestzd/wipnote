package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claudesettings"
	"github.com/shakestzd/wipnote/core/usage"
)

// usageTestProject is a project folder with a .wipnote/ store and a hermetic
// home, so no real config reaches the levers.
func usageTestProject(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	orig := claudesettings.ManagedPath
	claudesettings.ManagedPath = ""
	t.Cleanup(func() { claudesettings.ManagedPath = orig })
	t.Setenv(usage.KillSwitchEnv, "")
	clearNestedSessionEnv(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func withWipnoteOnPath(t *testing.T, on bool) {
	t.Helper()
	orig := lookPathFn
	lookPathFn = func(string) (string, error) {
		if on {
			return "/usr/local/bin/wipnote", nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPathFn = orig })
}

// A deny or ask rule that could name the command keeps it unwrapped, since
// Claude Code checks rules against the rewritten command.
func TestUsagePreTool_LeavesCommandsUnderDenyOrAskRules(t *testing.T) {
	dir := usageTestProject(t)
	withWipnoteOnPath(t, true)
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"),
		[]byte(`{"permissions":{"deny":["Bash(git push:*)"],"ask":["Bash(go test -run Slow:*)"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &toolUseContext{ProjectDir: dir, HgDir: filepath.Join(dir, ".wipnote"), SessionID: "s1"}
	for cmd, wrap := range map[string]bool{
		"go test ./...":                 true,
		"go test -run Slow ./...":       false,
		"go build ./... && git push":    false,
		"go test ./... && rm -rf build": false,
	} {
		res := &HookResult{}
		applyUsagePreTool(usageBashEvent(map[string]any{"command": cmd}), ctx, res)
		got := res.HookSpecificOutput != nil && res.HookSpecificOutput.UpdatedInput != nil
		if got != wrap {
			t.Errorf("%q wrapped = %v, want %v", cmd, got, wrap)
		}
	}
}

func usageBashEvent(input map[string]any) *CloudEvent {
	return &CloudEvent{ToolName: "Bash", ToolInput: input, Harness: HarnessClaude, PermissionMode: "bypassPermissions"}
}

func TestUsagePreTool_WrapsNoisyBashAndCarriesEveryField(t *testing.T) {
	dir := usageTestProject(t)
	withWipnoteOnPath(t, true)
	ctx := &toolUseContext{ProjectDir: dir, HgDir: filepath.Join(dir, ".wipnote"), SessionID: "s1"}
	in := map[string]any{"command": "go test ./...", "description": "run tests", "timeout": 120000.0}
	res := &HookResult{}
	applyUsagePreTool(usageBashEvent(in), ctx, res)
	if res.HookSpecificOutput == nil || res.HookSpecificOutput.UpdatedInput == nil {
		t.Fatal("noisy command not wrapped")
	}
	up := res.HookSpecificOutput.UpdatedInput
	if up["command"] != "wipnote clip -- 'go test ./...'" {
		t.Errorf("command = %v", up["command"])
	}
	if up["description"] != "run tests" || up["timeout"] != 120000.0 {
		t.Errorf("updatedInput dropped a field: %v", up)
	}
	if in["command"] != "go test ./..." {
		t.Error("the original input was mutated")
	}
}

func TestUsagePreTool_LeavesBashAlone(t *testing.T) {
	dir := usageTestProject(t)
	ctx := &toolUseContext{ProjectDir: dir, HgDir: filepath.Join(dir, ".wipnote"), SessionID: "s1"}
	cases := []struct {
		name   string
		input  map[string]any
		onPath bool
		ev     func(*CloudEvent)
	}{
		{"bounded", map[string]any{"command": "go test ./... | tail -20"}, true, nil},
		{"interactive", map[string]any{"command": "pytest -i"}, true, nil},
		{"backgrounded flag", map[string]any{"command": "go test ./...", "run_in_background": true}, true, nil},
		{"backgrounded &", map[string]any{"command": "go test ./... &"}, true, nil},
		{"wipnote not on PATH", map[string]any{"command": "go test ./..."}, false, nil},
		{"codex harness", map[string]any{"command": "go test ./..."}, true, func(e *CloudEvent) { e.Harness = HarnessCodex }},
		{"default permission mode", map[string]any{"command": "go test ./..."}, true, func(e *CloudEvent) { e.PermissionMode = "default" }},
		{"dontAsk mode", map[string]any{"command": "go test ./..."}, true, func(e *CloudEvent) { e.PermissionMode = "dontAsk" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withWipnoteOnPath(t, c.onPath)
			ev := usageBashEvent(c.input)
			if c.ev != nil {
				c.ev(ev)
			}
			res := &HookResult{}
			applyUsagePreTool(ev, ctx, res)
			if res.HookSpecificOutput != nil {
				t.Errorf("rewrote %v", res.HookSpecificOutput.UpdatedInput)
			}
		})
	}
}

func TestUsagePreTool_SwitchOffViaConfig(t *testing.T) {
	dir := usageTestProject(t)
	withWipnoteOnPath(t, true)
	_ = os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(`{"usage":{"clip_bash":false}}`), 0o644)
	res := &HookResult{}
	applyUsagePreTool(usageBashEvent(map[string]any{"command": "go test ./..."}), &toolUseContext{ProjectDir: dir}, res)
	if res.HookSpecificOutput != nil {
		t.Error("clip_bash=false still wrapped")
	}
}

func TestUsagePreTool_ReadLimitAboveThresholdOnly(t *testing.T) {
	dir := usageTestProject(t)
	big := filepath.Join(dir, "big.log")
	small := filepath.Join(dir, "small.log")
	_ = os.WriteFile(big, []byte(strings.Repeat("0123456789\n", 20_000)), 0o644)
	_ = os.WriteFile(small, []byte("tiny\n"), 0o644)
	ctx := &toolUseContext{ProjectDir: dir, HgDir: filepath.Join(dir, ".wipnote"), SessionID: "s1"}

	res := &HookResult{}
	applyUsagePreTool(&CloudEvent{ToolName: "Read", ToolInput: map[string]any{"file_path": small}, Harness: HarnessClaude}, ctx, res)
	if res.HookSpecificOutput != nil || res.AdditionalContext != "" {
		t.Error("small read changed")
	}
	res = &HookResult{}
	applyUsagePreTool(&CloudEvent{ToolName: "Read", ToolInput: map[string]any{"file_path": big}, Harness: HarnessClaude}, ctx, res)
	if res.HookSpecificOutput == nil || res.HookSpecificOutput.UpdatedInput["limit"] != usage.DefaultConfig().ReadLimitLines {
		t.Fatalf("big read not limited: %+v", res.HookSpecificOutput)
	}
	if !strings.Contains(res.AdditionalContext, "offset") {
		t.Errorf("no note on reading further: %q", res.AdditionalContext)
	}
	if acts := usage.ReadActions(filepath.Join(dir, ".wipnote"), time.Time{}); len(acts) != 1 || acts[0].Kind != usage.ActionReadLimit {
		t.Errorf("actions = %+v", acts)
	}
}

// transcriptAt writes a main-session transcript whose last call had ctx
// tokens of context, made at ts.
func transcriptAt(t *testing.T, dir string, ctx int64, ts time.Time) string {
	t.Helper()
	p := filepath.Join(dir, "transcripts", "sess.jsonl")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"m-%d","usage":{"input_tokens":0,"cache_read_input_tokens":%d,"output_tokens":1}}}`+"\n",
		ts.UTC().Format(time.RFC3339Nano), ts.UnixNano(), ctx)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(line)
	_ = f.Close()
	return p
}

func readyProject(t *testing.T, sid string) string {
	t.Helper()
	dir := usageTestProject(t)
	putResumeNotes(t, dir, briefItemID)
	holdRoot(t, dir, sid, briefItemID, time.Minute)
	return dir
}

func TestUsageHandoff_OncePerThresholdPerSession(t *testing.T) {
	dir := readyProject(t, "s1")
	ev := &CloudEvent{SessionID: "s1", TranscriptPath: transcriptAt(t, dir, 100_000, time.Now())}
	if msg := usageHandoffOnStop(ev, dir, "s1").SystemMessage; msg != "" {
		t.Errorf("below threshold: %q", msg)
	}
	transcriptAt(t, dir, 260_000, time.Now())
	msg := usageHandoffOnStop(ev, dir, "s1").SystemMessage
	if !strings.Contains(msg, "Handoff saved") || !strings.Contains(msg, "/clear") {
		t.Fatalf("first threshold: %q", msg)
	}
	if again := usageHandoffOnStop(ev, dir, "s1").SystemMessage; again != "" {
		t.Errorf("first threshold fired twice: %q", again)
	}
	transcriptAt(t, dir, 520_000, time.Now())
	second := usageHandoffOnStop(ev, dir, "s1").SystemMessage
	if !strings.Contains(second, "units") {
		t.Errorf("second threshold must name the cost per call: %q", second)
	}
	if again := usageHandoffOnStop(ev, dir, "s1").SystemMessage; again != "" {
		t.Errorf("second threshold fired twice: %q", again)
	}
	if _, err := os.Stat(filepath.Join(dir, ".wipnote", "sessions", "s1", usageHandoffFile)); err != nil {
		t.Errorf("handoff file: %v", err)
	}
}

func TestUsageHandoff_SubagentsIgnored(t *testing.T) {
	dir := usageTestProject(t)
	p := transcriptAt(t, dir, 900_000, time.Now())
	sub := filepath.Join(dir, "transcripts", "sess", "subagents", "agent-1.jsonl")
	_ = os.MkdirAll(filepath.Dir(sub), 0o755)
	data, _ := os.ReadFile(p)
	_ = os.WriteFile(sub, data, 0o644)
	for _, ev := range []*CloudEvent{
		{SessionID: "s1", TranscriptPath: sub},
		{SessionID: "s1", TranscriptPath: p, AgentID: "agent-abc"},
	} {
		if msg := usageHandoffOnStop(ev, dir, "s1").SystemMessage; msg != "" {
			t.Errorf("subagent triggered a handoff: %q", msg)
		}
		if msg := usageColdResume(ev, dir, "s1", coldResumeInput{}, time.Now().Add(2*time.Hour)); msg != "" {
			t.Errorf("subagent triggered a cold-resume note: %q", msg)
		}
	}
}

func TestUsageColdResume_TTLAndOncePerGap(t *testing.T) {
	dir := usageTestProject(t)
	last := time.Now().Add(-10 * time.Minute)
	ev := &CloudEvent{SessionID: "s1", TranscriptPath: transcriptAt(t, dir, 240_000, last)}
	msg := usageColdResume(ev, dir, "s1", coldResumeInput{}, time.Now())
	if !strings.Contains(msg, "240k") || !strings.Contains(msg, "300k units") {
		t.Fatalf("5-minute cache, 10 min idle: %q", msg)
	}
	if again := usageColdResume(ev, dir, "s1", coldResumeInput{}, time.Now()); again != "" {
		t.Errorf("fired twice for one gap: %q", again)
	}
	warm := false
	if m := usageColdResume(ev, dir, "s2", coldResumeInput{ctx: 240_000, expired: &warm}, time.Now()); m != "" {
		t.Errorf("Claude Code says warm, still warned: %q", m)
	}
}

func TestUsageColdResume_OneHourCacheStaysWarm(t *testing.T) {
	dir := usageTestProject(t)
	p := filepath.Join(dir, "t.jsonl")
	ts := time.Now().Add(-30 * time.Minute).UTC().Format(time.RFC3339Nano)
	_ = os.WriteFile(p, []byte(`{"type":"assistant","timestamp":"`+ts+`","message":{"id":"x","usage":{"input_tokens":0,"cache_read_input_tokens":200000,"cache_creation":{"ephemeral_1h_input_tokens":5000},"output_tokens":1}}}`+"\n"), 0o644)
	ev := &CloudEvent{SessionID: "s1", TranscriptPath: p}
	if m := usageColdResume(ev, dir, "s1", coldResumeInput{}, time.Now()); m != "" {
		t.Errorf("1-hour cache is warm at 30 min: %q", m)
	}
	if m := usageColdResume(ev, dir, "s1", coldResumeInput{}, time.Now().Add(45*time.Minute)); !strings.Contains(m, "410k units") {
		t.Errorf("1-hour cache cold at 75 min, priced at 2x: %q", m)
	}
}

func TestUsageSessionStart_DelegateHintOnceAndHandoffPickup(t *testing.T) {
	dir := usageTestProject(t)
	start := &CloudEvent{Source: "startup"}
	first := usageSessionStart(start, dir, "s1")
	if !strings.Contains(first, "subagent") || strings.Count(first, "\n") != 1 {
		t.Errorf("hint must be two lines: %q", first)
	}
	if again := usageSessionStart(start, dir, "s1"); again != "" {
		t.Errorf("hint repeated in the same session: %q", again)
	}
	if r := usageSessionStart(&CloudEvent{Source: "resume"}, dir, "s3"); r != "" {
		t.Errorf("resume text must stay unchanged: %q", r)
	}

	path := writeUsageHandoff(dir, "old", 300_000)
	if path == "" {
		t.Fatal("handoff not written")
	}
	// Still running: its handoff is for its own successor, not anyone else.
	if got := pickUpHandoff(dir, "other", false, time.Now()); got != "" {
		t.Errorf("a running session's handoff was handed out: %q", got)
	}
	// Ended by exit, not /clear: a new session gets a pointer, /clear nothing.
	if writeUsageHandoff(dir, "exited", 300_000) == "" {
		t.Fatal("handoff not written")
	}
	RecordSessionEndNote(&CloudEvent{SessionID: "exited", Reason: "prompt_input_exit"}, dir)
	if got := pickUpHandoff(dir, "other", false, time.Now()); !strings.Contains(got, "A handoff from") {
		t.Errorf("no pointer to an ended session's handoff: %q", got)
	}
	if got := pickUpHandoff(dir, "other", true, time.Now()); got != "" {
		t.Errorf("/clear took a handoff from a session that did not /clear: %q", got)
	}
	RecordSessionEndNote(&CloudEvent{SessionID: "old", Reason: "clear"}, dir)
	got := usageSessionStart(&CloudEvent{Source: "clear"}, dir, "new")
	if !strings.Contains(got, "# Handoff from session old") {
		t.Errorf("handoff not injected after /clear: %q", got)
	}
	if again := pickUpHandoff(dir, "newer", true, time.Now()); again != "" {
		t.Errorf("a picked-up handoff was injected again: %q", again)
	}
}

func TestUsageColdBlock_HoldsFirstPromptOncePerGap(t *testing.T) {
	dir := readyProject(t, "s1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv(DelegateRunEnv, "")
	last := time.Now().Add(-10 * time.Minute)
	ev := &CloudEvent{SessionID: "s1", Prompt: "keep going", TranscriptPath: transcriptAt(t, dir, 240_000, last)}
	reason := usageColdBlock(ev, dir, "s1", time.Now())
	if !strings.Contains(reason, "held this prompt") || !strings.Contains(reason, "cold_resume_block=false") {
		t.Fatalf("cold, 240k: want a hold, got %q", reason)
	}
	st := ColdResumeStatus(dir, "s1", ev.TranscriptPath, time.Now())
	if !st.Cold || !st.FreshStart || st.Prompt != "keep going" || st.Label == "" {
		t.Errorf("status after the hold: %+v", st)
	}
	fresh := ManualFreshStart(dir, "s1", ev.TranscriptPath, time.Now(), false)
	if fresh.Handoff == "" || fresh.Prompt != "keep going" {
		t.Errorf("fresh start: %+v", fresh)
	}
	if st := ColdResumeStatus(dir, "s1", ev.TranscriptPath, time.Now()); st.Prompt != "" {
		t.Errorf("held prompt returned twice: %q", st.Prompt)
	}
	if again := usageColdBlock(ev, dir, "s1", time.Now()); again != "" {
		t.Errorf("sent again must resume, got %q", again)
	}
}

func TestUsageColdBlock_ResendDropsHeldPrompt(t *testing.T) {
	dir := usageTestProject(t)
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv(DelegateRunEnv, "")
	ev := &CloudEvent{SessionID: "s1", Prompt: "keep going", TranscriptPath: transcriptAt(t, dir, 240_000, time.Now().Add(-10*time.Minute))}
	if usageColdBlock(ev, dir, "s1", time.Now()) == "" {
		t.Fatal("not held")
	}
	if usageColdBlock(ev, dir, "s1", time.Now()) != "" {
		t.Fatal("resend held")
	}
	if st := ColdResumeStatus(dir, "s1", ev.TranscriptPath, time.Now()); st.Prompt != "" {
		t.Errorf("a resent prompt is still offered as held: %q", st.Prompt)
	}
	// A prompt held in an earlier gap is never offered in a later one.
	_ = writeSessionFile(dir, "s1", coldPromptFile, []byte("old"))
	old := time.Now().Add(-3 * time.Hour)
	_ = os.Chtimes(filepath.Join(dir, ".wipnote", "sessions", "s1", coldPromptFile), old, old)
	if st := ColdResumeStatus(dir, "s1", ev.TranscriptPath, time.Now()); st.Prompt != "" {
		t.Errorf("a prompt from an earlier gap is offered: %q", st.Prompt)
	}
}

func TestUsageColdBlock_LetsThrough(t *testing.T) {
	dir := usageTestProject(t)
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv(DelegateRunEnv, "")
	cold := time.Now().Add(-10 * time.Minute)
	path := transcriptAt(t, dir, 240_000, cold)
	for _, p := range []string{"/clear", "<task-notification>\n<task-id>b1</task-id> done</task-notification>"} {
		if r := usageColdBlock(&CloudEvent{SessionID: "s1", Prompt: p, TranscriptPath: path}, dir, "s1", time.Now()); r != "" {
			t.Errorf("%q held: %q", p, r)
		}
	}
	warm := &CloudEvent{SessionID: "s2", Prompt: "hi", TranscriptPath: transcriptAt(t, t.TempDir(), 240_000, time.Now())}
	if r := usageColdBlock(warm, dir, "s2", time.Now()); r != "" {
		t.Errorf("warm cache held: %q", r)
	}
	smallEv := &CloudEvent{SessionID: "s3", Prompt: "hi", TranscriptPath: transcriptAt(t, t.TempDir(), 50_000, cold)}
	if r := usageColdBlock(smallEv, dir, "s3", time.Now()); r != "" {
		t.Errorf("small context held: %q", r)
	}
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
	if r := usageColdBlock(&CloudEvent{SessionID: "s5", Prompt: "hi", TranscriptPath: path}, dir, "s5", time.Now()); r != "" {
		t.Errorf("headless run held: %q", r)
	}
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv(DelegateRunEnv, "dlg-0123456789ab")
	if r := usageColdBlock(&CloudEvent{SessionID: "s6", Prompt: "hi", TranscriptPath: path}, dir, "s6", time.Now()); r != "" {
		t.Errorf("delegate worker held: %q", r)
	}
	t.Setenv(DelegateRunEnv, "")
	t.Setenv(usage.KillSwitchEnv, "off")
	if r := usageColdBlock(&CloudEvent{SessionID: "s4", Prompt: "hi", TranscriptPath: path}, dir, "s4", time.Now()); r != "" {
		t.Errorf("kill switch ignored: %q", r)
	}
}
