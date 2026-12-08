package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const limitSess = "11112222-3333-4444-5555-666677778888"

// fakeLimits installs a limit source with a settable clock and counts reads.
type fakeLimits struct {
	now    time.Time
	meters []HotLimit
	reads  int
}

func limitProject(t *testing.T, meters ...HotLimit) (string, *fakeLimits) {
	t.Helper()
	dir := newLedgerHookProject(t)
	t.Setenv(DelegateRunEnv, "")
	t.Setenv("WIPNOTE_USAGE_PROBE", "")
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	f := &fakeLimits{now: time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC), meters: meters}
	prev := Limits
	Limits = LimitSource{
		Now: func() time.Time { return f.now },
		Hot: func(string, time.Time) []HotLimit { f.reads++; return f.meters },
	}
	t.Cleanup(func() { Limits = prev })
	return dir, f
}

func fableMeter() HotLimit {
	return HotLimit{Kind: "weekly_scoped", Scope: "Fable", Percent: 74, ResetsAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
}

func editState(dir, tool, file string) *preToolState {
	return &preToolState{
		event: &CloudEvent{SessionID: limitSess, CWD: dir, ToolName: tool, ToolInput: map[string]any{"file_path": file}},
		ctx:   &toolUseContext{SessionID: limitSess, ProjectDir: dir, HgDir: filepath.Join(dir, ".wipnote")},
	}
}

func adviceFor(t *testing.T, st *preToolState) string {
	t.Helper()
	if out := guardLimitAdvisory(st); out != nil {
		t.Fatalf("the limit advisory must never decide a call: %+v", out.result)
	}
	return st.limitAdvisory
}

func switchModel(t *testing.T, dir, model string) {
	t.Helper()
	if _, err := PostModelSwitch(&CloudEvent{SessionID: limitSess, CWD: dir, ToModel: model}); err != nil {
		t.Fatal(err)
	}
}

func TestLimitAdvisoryForAMatchingModel(t *testing.T) {
	dir, _ := limitProject(t, fableMeter())
	switchModel(t, dir, "claude-FABLE-5-2")
	got := adviceFor(t, editState(dir, "Edit", filepath.Join(dir, "main.go")))
	want := "Limit advisory: weekly Fable is at 74% and this session runs claude-FABLE-5-2. " +
		"Delegate this edit with `wipnote delegate spawn --profile standard` or `--harness codex`."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestLimitAdvisoryEditTools(t *testing.T) {
	for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit"} {
		dir, _ := limitProject(t, fableMeter())
		switchModel(t, dir, "claude-fable-5-2")
		st := editState(dir, tool, filepath.Join(dir, "main.go"))
		if tool == "NotebookEdit" {
			st.event.ToolInput = map[string]any{"notebook_path": filepath.Join(dir, "a.ipynb")}
		}
		if adviceFor(t, st) == "" {
			t.Errorf("%s got no advisory", tool)
		}
	}
}

func TestLimitAdvisoryNone(t *testing.T) {
	allModels := HotLimit{Kind: "weekly_all", Percent: 95}
	cases := []struct {
		name, model, tool, file string
		meter                   HotLimit
		env                     string
		subagent                bool
	}{
		{name: "non-matching model", model: "claude-sonnet-5-5", meter: fableMeter()},
		{name: "unknown model", meter: fableMeter()},
		{name: "account-wide meter", model: "claude-fable-5-2", meter: allModels},
		{name: "read tool", model: "claude-fable-5-2", meter: fableMeter(), tool: "Read"},
		{name: "not a source file", model: "claude-fable-5-2", meter: fableMeter(), file: "notes.md"},
		{name: "delegate worker", model: "claude-fable-5-2", meter: fableMeter(), env: DelegateRunEnv},
		{name: "usage probe", model: "claude-fable-5-2", meter: fableMeter(), env: "WIPNOTE_USAGE_PROBE"},
		{name: "subagent", model: "claude-fable-5-2", meter: fableMeter(), subagent: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, _ := limitProject(t, c.meter)
			if c.model != "" {
				switchModel(t, dir, c.model)
			}
			if c.env != "" {
				t.Setenv(c.env, "1")
			}
			if c.tool == "" {
				c.tool = "Edit"
			}
			if c.file == "" {
				c.file = "main.go"
			}
			st := editState(dir, c.tool, filepath.Join(dir, c.file))
			st.ctx.IsSubagent = c.subagent
			if got := adviceFor(t, st); got != "" {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestLimitAdvisoryThrottle(t *testing.T) {
	dir, f := limitProject(t, fableMeter())
	switchModel(t, dir, "claude-fable-5-2")
	edit := func() string { return adviceFor(t, editState(dir, "Edit", filepath.Join(dir, "main.go"))) }
	if edit() == "" {
		t.Fatal("no first advisory")
	}
	f.now = f.now.Add(9 * time.Minute)
	if got := edit(); got != "" || f.reads != 1 {
		t.Fatalf("within 10 minutes: %q, reads %d", got, f.reads)
	}
	f.now = f.now.Add(time.Minute)
	if edit() == "" {
		t.Fatal("no advisory after 10 minutes")
	}
}

func TestLimitAdvisoryReachesTheAgent(t *testing.T) {
	dir, _ := limitProject(t, fableMeter())
	switchModel(t, dir, "claude-fable-5-2")
	st := editState(dir, "Edit", filepath.Join(dir, "main.go"))
	adviceFor(t, st)
	result, err := st.recordAndAllow()
	if err != nil || result.Decision == "block" || !strings.Contains(result.AdditionalContext, "Limit advisory: weekly Fable") {
		t.Fatalf("result %+v err %v", result, err)
	}
}

func TestLimitSourcePanicNeverFailsTheHook(t *testing.T) {
	dir, _ := limitProject(t)
	switchModel(t, dir, "claude-fable-5-2")
	Limits.Hot = func(string, time.Time) []HotLimit { panic("bad history") }
	if got := adviceFor(t, editState(dir, "Edit", filepath.Join(dir, "main.go"))); got != "" {
		t.Fatalf("got %q", got)
	}
	result := &HookResult{}
	AddLimitWarning("user-prompt", HarnessClaude, &CloudEvent{SessionID: limitSess, CWD: dir}, result)
	if result.AdditionalContext != "" {
		t.Fatalf("got %q", result.AdditionalContext)
	}
}

func TestSessionStartRecordsTheModel(t *testing.T) {
	projectDir := newLedgerHookProject(t)
	database, err := openWipnoteTestDB(t, projectDir)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()
	start := func(model string) {
		if _, err := SessionStart(&CloudEvent{SessionID: limitSess, CWD: projectDir, Model: model}, projectDir); err != nil {
			t.Fatal(err)
		}
	}
	start("claude-fable-5-2")
	if got := SessionModel(projectDir, limitSess); got != "claude-fable-5-2" {
		t.Fatalf("after start %q", got)
	}
	start("") // a restart without the field keeps the last known model
	if got := SessionModel(projectDir, limitSess); got != "claude-fable-5-2" {
		t.Fatalf("after start without model %q", got)
	}
}

func TestPostModelSwitchRecordsToModel(t *testing.T) {
	dir, _ := limitProject(t)
	event, err := ParseEventForHarness(HarnessClaude, []byte(`{"session_id":"`+limitSess+`","cwd":"`+dir+
		`","hook_event_name":"PostModelSwitch","from_model":"claude-fable-5-2","to_model":"claude-opus-5-5"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PostModelSwitch(event); err != nil {
		t.Fatal(err)
	}
	if got := SessionModel(dir, limitSess); got != "claude-opus-5-5" {
		t.Fatalf("got %q", got)
	}
}

func TestPostModelSwitchOutsideAProjectWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	switchModel(t, dir, "claude-opus-5-5")
	if _, err := os.Stat(filepath.Join(dir, ".wipnote")); !os.IsNotExist(err) {
		t.Fatalf("created a store: %v", err)
	}
}

func TestYoloDirectEditWarningReachesTheAgentOnce(t *testing.T) {
	dir, _ := limitProject(t)
	run := func() string {
		st := editState(dir, "Edit", filepath.Join(dir, "main.go"))
		st.ctx.IsYoloMode = true
		if out := guardYoloSession(st); out != nil {
			t.Fatalf("blocked: %s", out.result.Reason)
		}
		result, err := st.recordAndAllow()
		if err != nil {
			t.Fatal(err)
		}
		return result.AdditionalContext
	}
	if got := run(); !strings.Contains(got, "Orchestrator writing directly instead of delegating.") {
		t.Fatalf("first edit: %q", got)
	}
	if got := run(); strings.Contains(got, "Orchestrator writing directly") {
		t.Fatalf("repeated: %q", got)
	}
}

func TestYoloDirectEditWarningSkipsDelegateWorkers(t *testing.T) {
	dir, _ := limitProject(t)
	t.Setenv(DelegateRunEnv, "dlg-1")
	st := editState(dir, "Edit", filepath.Join(dir, "main.go"))
	st.ctx.IsYoloMode = true
	guardYoloSession(st)
	if st.orchestratorWriteAdvisory != "" {
		t.Fatalf("got %q", st.orchestratorWriteAdvisory)
	}
}

// The acceptance case: an Edit by a top-tier main model, through every guard.
func TestPreToolUseGivesTheLimitAdvisory(t *testing.T) {
	dir, _ := limitProject(t, fableMeter())
	setupTestDB(t)
	t.Setenv("WIPNOTE_SESSION_ID", limitSess)
	openCanonicalClaim(t, filepath.Join(dir, ".wipnote"), limitSess, limitSess, "claude-code", "feat-0000aaaa")
	switchModel(t, dir, "claude-fable-5-2")
	result, err := PreToolUse(&CloudEvent{SessionID: limitSess, AgentID: "claude-code", CWD: dir, ToolName: "Edit",
		PermissionMode: "acceptEdits", ToolUseID: "limit-edit",
		ToolInput: map[string]any{"file_path": filepath.Join(dir, "main.go")}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision == "block" || !strings.Contains(result.AdditionalContext, "Limit advisory: weekly Fable is at 74%") {
		t.Fatalf("result %+v", result)
	}
}
