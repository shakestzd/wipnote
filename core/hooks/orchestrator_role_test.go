package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func toolEvent(name string) *CloudEvent {
	return &CloudEvent{ToolName: name, ToolInput: map[string]any{"file_path": "main.go"}}
}

func guidanceProject(t *testing.T) string {
	t.Helper()
	t.Setenv(OrchestratorRescueEnv, "")
	t.Setenv(DelegateRunEnv, "")
	return orchestratorFixture(t, OrchestratorConfig{Enabled: true, Mode: OrchestratorModeGuidance})
}

func advise(t *testing.T, projectDir, tool string, subagent bool) string {
	t.Helper()
	advisory, block := checkOrchestratorStrictGuard(toolEvent(tool), orchestratorCtx(projectDir, subagent))
	if block != "" {
		t.Fatalf("%s: unexpected block %q", tool, block)
	}
	return advisory
}

func TestOrchestratorRole_NoConfigNoAdvisory(t *testing.T) {
	t.Setenv(DelegateRunEnv, "")
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := advise(t, projectDir, "Edit", false); got != "" {
		t.Fatalf("no config must mean no advisory, got %q", got)
	}
}

func TestOrchestratorRole_RootEditAdvises(t *testing.T) {
	got := advise(t, guidanceProject(t), "Edit", false)
	for _, want := range []string{"orchestrator advisory", "Edit", "wipnote delegate",
		"patch-coder", "feature-coder", "architect-coder"} {
		if !strings.Contains(got, want) {
			t.Errorf("advisory %q lacks %q", got, want)
		}
	}
}

func TestOrchestratorRole_DelegateWorkerExempt(t *testing.T) {
	projectDir := guidanceProject(t)
	t.Setenv(DelegateRunEnv, "dlg-test")
	if got := advise(t, projectDir, "Edit", false); got != "" {
		t.Fatalf("a delegate worker must not be advised, got %q", got)
	}
}

func TestOrchestratorRole_SubagentExempt(t *testing.T) {
	if got := advise(t, guidanceProject(t), "Edit", true); got != "" {
		t.Fatalf("a subagent must not be advised, got %q", got)
	}
}

func TestOrchestratorRole_OncePerWriteAndOncePerOther(t *testing.T) {
	projectDir := guidanceProject(t)
	if advise(t, projectDir, "Edit", false) == "" {
		t.Fatal("first Edit must advise")
	}
	for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit", "apply_patch"} {
		if got := advise(t, projectDir, tool, false); got != "" {
			t.Errorf("second write tool %s advised again: %q", tool, got)
		}
	}
	if advise(t, projectDir, "Grep", false) == "" {
		t.Fatal("first Grep after an Edit must advise")
	}
	if got := advise(t, projectDir, "Glob", false); got != "" {
		t.Errorf("second other tool advised again: %q", got)
	}
}
