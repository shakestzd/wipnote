package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

const agyHelp = "Usage of agy:\n  --mode                          Set the agent execution mode for this session (accept-edits, auto, plan)\n  --model                         Model\n"

// bug-9ebfb576: nobody watches a delegated worker, so agy starts in auto mode
// unless the caller, the user's settings or an older agy says otherwise.
// wipnote:size-ok: one table of choices and one assertion.
func TestAgyAutoMode(t *testing.T) {
	auto := []string{"--mode", "auto"}
	for _, tt := range []struct {
		name     string
		harness  string
		flags    []string
		settings string // "" writes no file
		help     string
		helpErr  error
		want     []string
	}{
		{name: "nothing chosen", want: auto},
		{name: "a model is no mode choice", flags: []string{"--model", "flash"}, want: []string{"--mode", "auto", "--model", "flash"}},
		{name: "--mode", flags: []string{"--mode", "plan"}, want: []string{"--mode", "plan"}},
		{name: "--mode=", flags: []string{"--mode=accept-edits"}, want: []string{"--mode=accept-edits"}},
		{name: "one dash", flags: []string{"-mode", "plan"}, want: []string{"-mode", "plan"}},
		{name: "--sandbox", flags: []string{"--sandbox"}, want: []string{"--sandbox"}},
		{name: "--dangerously-skip-permissions", flags: []string{"--dangerously-skip-permissions"}, want: []string{"--dangerously-skip-permissions"}},
		{name: "a value that looks like a mode flag", flags: []string{"--add-dir", "--sandbox"}, want: []string{"--mode", "auto", "--add-dir", "--sandbox"}},
		{name: "a mode after a flag wipnote does not know", flags: []string{"--brand-new", "x", "--mode", "plan"}, want: []string{"--brand-new", "x", "--mode", "plan"}},
		{name: "a sandbox value agy refuses", flags: []string{"--sandbox=maybe"}, want: []string{"--sandbox=maybe"}},
		{name: "a mode after --", flags: []string{"--", "--mode", "plan"}, want: []string{"--mode", "auto", "--", "--mode", "plan"}},
		{name: "a saved mode", settings: `{"agentMode": "plan"}`, want: nil},
		{name: "a saved default mode", settings: `{"agentMode": ""}`, want: nil},
		{name: "settings with no mode", settings: `{"colorScheme": "dark"}`, want: auto},
		{name: "empty settings file", settings: "\n", want: auto},
		{name: "settings that are not JSON", settings: "{", want: nil},
		{name: "agy without --mode", help: "Usage of agy:\n  --model   Model, or auto\n", want: nil},
		{name: "agy whose --mode has no auto", help: "  --mode   Set the mode (accept-edits, plan)\n  --x   auto\n", want: nil},
		{name: "help failed", help: agyHelp, helpErr: errors.New("timeout"), want: nil},
		{name: "a Claude worker", harness: HarnessClaude, want: nil},
		{name: "a Codex worker", harness: HarnessCodex, want: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if tt.settings != "" {
				if err := os.WriteFile(path, []byte(tt.settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			harness, help := tt.harness, tt.help
			if harness == "" {
				harness = HarnessAntigravity
			}
			if help == "" {
				help = agyHelp
			}
			got := AgyAutoMode(Info{Harness: harness, Flags: tt.flags}, path, func() (string, error) { return help, tt.helpErr })
			if !slices.Equal(got.Flags, tt.want) {
				t.Fatalf("flags %q, want %q", got.Flags, tt.want)
			}
		})
	}
}

// A resume that chooses nothing keeps the old run's flags. The mode is added
// at boot and never recorded, so no resume passes it twice.
func TestAgyAutoMode_SpawnThenResume(t *testing.T) {
	help := func() (string, error) { return agyHelp, nil }
	boot := func(info Info) []string {
		return BootArgv("wipnote", AgyAutoMode(info, "", help), "")
	}
	for _, tt := range []struct {
		name  string
		extra []string
		want  string
	}{
		{"nothing chosen", nil, "auto"},
		{"plan chosen", []string{"--mode", "plan"}, "plan"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			o := e.opts("w1")
			o.Harness, o.Profile, o.Brief, o.Extra = HarnessAntigravity, "", "", tt.extra
			e.herdr.exitOnEnter = true
			s, err := Spawn(context.Background(), e.deps, o)
			if err != nil {
				t.Fatal(err)
			}
			e.event(s.Run, "conv-1", "session_start")
			e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: "agy"})
			p := e.herdr.pane(PaneOf(s))
			p.screen, p.styled = "? for shortcuts\n", agyScreen(t, "idle")
			if res := stop(t, e, "w1"); !res.PaneClosed {
				t.Fatalf("stop: %+v", res)
			}
			old, err := ReadInfo(e.runFolder(s.Run))
			if err != nil {
				t.Fatal(err)
			}
			r := e.resumeOpts("w2")
			r.Brief = ""
			_, info := resume(t, e, r, "w1")
			for step, argv := range map[string][]string{"spawn": boot(old), "resume": boot(info)} {
				at := slices.Index(argv, "--mode")
				if at < 0 || argv[at+1] != tt.want || slices.Contains(argv[at+1:], "--mode") {
					t.Errorf("%s argv %q, want one --mode %s", step, argv, tt.want)
				}
			}
			if at := slices.Index(boot(info), "--resume"); at < 0 {
				t.Errorf("the resumed worker lost --resume: %q", boot(info))
			}
		})
	}
}
