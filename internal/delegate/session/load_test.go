package session

import (
	"strings"
	"testing"
)

func TestLocalLoad(t *testing.T) {
	limits := LoadLimits{MaxLoadPerCore: 4, MinFreeSwapMiB: 512, MaxLocalWorkers: 6}
	for _, tc := range []struct {
		load MachineLoad
		want string
	}{
		{MachineLoad{4, 512, 5, 2048}, ""},
		{MachineLoad{4.25, 512, 5, 2048}, "4.25 per core exceeds 4"},
		{MachineLoad{2, 511, 5, 2048}, "511 MiB free swap below 512"},
		{MachineLoad{2, 512, 6, 2048}, "6 local workers at limit 6"},
		{MachineLoad{1, -1, 0, 2048}, ""},
	} {
		got := tc.load.Refusal("host", limits)
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%+v: %q want %q", tc.load, got, tc.want)
		}
		if got := tc.load.Refusal("cloud", limits); got != "" {
			t.Errorf("cloud: %s", got)
		}
	}
}

func TestMachineWorkers(t *testing.T) {
	lines := `1 /usr/bin/wipnote codex --in-place -- hello
2 wipnote delegate run -- claude -p x
2 wipnote delegate run-pane xyz
3 wipnote delegate run codex exec current
2 wipnote delegate spawn x
/bin/sh -c wipnote delegate run
2 wipnote claude
2 wipnote delegate run --cloud
2 wipnote antigravity --in-place`
	if n := localWorkers(lines, 3); n != 3 {
		t.Fatalf("workers %d want 3", n)
	}
	if n := localWorkers(lines, 0); n != 4 {
		t.Fatalf("workers %d want 4", n)
	}
}

func TestMachineRead(t *testing.T) {
	m, err := ReadMachineLoad()
	if err != nil {
		t.Skipf("this machine hides a reading: %v", err) // a sandbox can deny ps
	}
	if m.PerCore < 0 || m.FreeSwapMiB < -1 || m.Workers < 0 {
		t.Fatalf("load %+v", m)
	}
}

func TestMachineWorkersRootFlags(t *testing.T) {
	lines := `1 wipnote --project-dir X delegate run codex exec x
2 wipnote --project-dir=/tmp/y delegate run claude -p x
3 wipnote --project-dir X delegate run-pane foo
4 wipnote --project-dir X delegate run codex exec self
5 wipnote --project-dir X codex --in-place
6 wipnote other delegate run`
	if n := localWorkers(lines, 4); n != 3 {
		t.Fatalf("counted %d workers, want 3", n)
	}
}

func TestMachineReadWithoutPS(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m, err := withLocalWorkers(32, swapMiB(256<<20, 123<<20), nil)
	if err == nil || !strings.Contains(err.Error(), "workers") || m.PerCore <= 0 || m.FreeSwapMiB != 123 || m.TotalSwapMiB != 256 {
		t.Fatalf("lost load after ps failed: %+v %v", m, err)
	}
}

func TestMachineWorkersHerdrClaude(t *testing.T) {
	lines := `1 wipnote delegate run -- claude -p review
2 wipnote claude --in-place --name review -- review --session-id abc --settings /repo/.wipnote/delegate/runs/dlg-0123456789abcdef/claude-settings.json
3 wipnote claude --in-place --name plain -- hello --settings /repo/claude-settings.json`
	if n := localWorkers(lines, 99); n != 2 {
		t.Fatalf("counted %d workers, want 2", n)
	}
}

func TestMachineWorkersDelegateFlags(t *testing.T) {
	for command, want := range map[string]int{"run": 1, "spawn": 0} {
		for _, flag := range []string{"--project-dir /repo", "--project-dir=/repo"} {
			for _, prefix := range []string{flag + " delegate", "delegate " + flag} {
				line := "1 wipnote " + prefix + " " + command + " worker"
				if n := localWorkers(line, 2); n != want {
					t.Errorf("%s: counted %d, want %d", line, n, want)
				}
			}
		}
	}
	if n := localWorkers("1 wipnote delegate --project-dir /repo run --cloud\n2 wipnote delegate --project-dir=/repo run-pane xyz\n3 wipnote delegate --project-dir", 0); n != 0 {
		t.Errorf("counted %d nonworkers", n)
	}
}

func TestMachineWorkersClaudeSettingsSpaces(t *testing.T) {
	lines := `1 wipnote delegate run -- claude -p review
2 wipnote claude --in-place --name review -- review --settings /my repo/agent files/runs/dlg-0123456789abcdef/claude-settings.json --verbose
3 wipnote claude --in-place --settings /my repo/other/claude-settings.json`
	if n := localWorkers(lines, 99); n != 2 {
		t.Fatalf("counted %d workers, want 2", n)
	}
}
