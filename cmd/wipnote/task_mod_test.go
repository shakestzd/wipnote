package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
)

func TestTaskModGuardIsSynchronous(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin", "hooks", "hooks.json"))
	must(t, err)
	var cfg struct {
		Hooks struct {
			TaskCreated []struct{ Hooks []struct{ Async bool } }
		}
	}
	must(t, json.Unmarshal(raw, &cfg))
	if cfg.Hooks.TaskCreated[0].Hooks[0].Async {
		t.Fatal("async guard cannot block creation")
	}
}
func TestTaskModWho(t *testing.T) {
	if !strings.Contains(resolveTaskTrackingInfo("claude-code").Detail, "wipnote task") {
		t.Fatal("who still describes mirroring")
	}
}
func TestTaskModNoMirrorCommands(t *testing.T) {
	root := buildRoot()
	for _, name := range []string{"add-task-step", "complete-task-step"} {
		cmd, _, _ := root.Find([]string{"feature", name})
		if cmd != nil && cmd.Name() == name {
			t.Errorf("still registered %s", name)
		}
	}
}

func TestTaskModGuardWireFormat(t *testing.T) {
	for _, tc := range []struct{ name, headless, override string }{{"headless", "1", "claude"}, {"without launcher", "", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(headlessHookEnv, tc.headless)
			t.Setenv("CLAUDE_CODE_ENTRYPOINT", "")
			t.Setenv("WIPNOTE_AGENT_ID", "")
			old := hookHarnessOverride
			hookHarnessOverride = tc.override
			t.Cleanup(func() { hookHarnessOverride = old })
			out, _, err := captureHookCommand(t, []byte(`{"hook_event_name":"TaskCreated"}`), func() error { return runHookNamed("task-created", hooks.TaskCreated) })
			if err != nil || !strings.Contains(out, `"decision":"block"`) {
				t.Fatal(out, err)
			}
		})
	}
}

func TestTaskGuardCommand(t *testing.T) {
	for _, name := range []string{"read", "parse", "outside", "project"} {
		t.Run(name, func(t *testing.T) {
			dir := newExternalProject(t).code
			if name != "outside" {
				must(t, os.MkdirAll(filepath.Join(dir, ".wipnote", "features"), 0755))
			}
			input := []byte(`{"hook_event_name":"TaskCreated","cwd":"` + dir + `"}`)
			if name == "parse" {
				input = []byte("{")
			}
			out, _, err := captureHookCommand(t, input, func() error {
				if name == "read" {
					if err := os.Stdin.Close(); err != nil {
						return err
					}
				}
				cmd := hookCmd()
				cmd.SetArgs([]string{"task-created"})
				return cmd.Execute()
			})
			if err != nil || strings.Contains(out, `"decision":"block"`) != (name != "outside") || name != "outside" && !strings.Contains(out, `"reason":"`) {
				t.Fatal(out, err)
			}
		})
	}
}
