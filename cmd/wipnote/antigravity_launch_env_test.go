package main

import (
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
)

// bug-46edc37b: the launcher must hand the work item to the agy session, so
// the first hook event can claim it under the conversation id.
func TestAntigravityLaunchEnv_CarriesTheWorkItem(t *testing.T) {
	got := antigravityLaunchEnv([]string{"A=1"}, "feat-aaaa1111")
	want := hooks.LaunchWorkItemEnv + "=feat-aaaa1111"
	if len(got) < 2 || got[0] != "A=1" || got[1] != want {
		t.Errorf("env = %v, want [A=1 %s]", got, want)
	}
	if got := antigravityLaunchEnv([]string{"A=1"}, ""); len(got) != 1 {
		t.Errorf("no work item must add nothing, got %v", got)
	}
}

func TestLaunchCarriesClaimOwner(t *testing.T) {
	for _, key := range []string{"CLAUDE_CODE_SESSION_ID", "CLAUDE_SESSION_ID", "CODEX_THREAD_ID", "ANTIGRAVITY_SESSION_ID"} {
		t.Setenv(key, "")
	}
	t.Setenv("WIPNOTE_SESSION_ID", "launcher")
	got := antigravityLaunchEnv(nil, "item")
	if len(got) != 2 || got[1] != "WIPNOTE_LAUNCH_SESSION=launcher" {
		t.Fatal(got)
	}
}
