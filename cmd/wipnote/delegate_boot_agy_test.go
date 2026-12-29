package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// agyUserHome points HOME at a folder whose agy settings hold settings ("" for
// no file) and describes the installed agy by its help text.
func agyUserHome(t *testing.T, settings, help string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if settings != "" {
		writeFiles(t, filepath.Join(home, ".gemini", "antigravity-cli"), map[string]string{"settings.json": settings})
	}
	prev := agyHelpFn
	agyHelpFn = func() (string, error) { return help, nil }
	t.Cleanup(func() { agyHelpFn = prev })
}

// bootAgyWorker boots an Antigravity worker with info's flags and resumed
// session, if any, and returns the launcher argv boot would exec.
func bootAgyWorker(t *testing.T, info session.Info) []string {
	t.Helper()
	dir := delegateSessionProject(t)
	store, err := runstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	row, err := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Open(delegationledger.Record{
		Mode: delegationledger.ModeInteractive, Harness: "antigravity", Name: "w1", WorkItem: "feat-0a1b2c3d",
	})
	if err != nil {
		t.Fatal(err)
	}
	rf, err := store.CreateRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	info.Run, info.Name, info.Harness, info.Cwd = row.ID, "w1", "antigravity", dir
	if err := session.WriteInfo(rf, info); err != nil {
		t.Fatal(err)
	}
	var argv []string
	delegateBootExec = func(_ string, a, _ []string) error { argv = a; return nil }
	t.Cleanup(func() { delegateBootExec = defaultBootExec })
	t.Chdir(t.TempDir()) // boot changes to the worker's cwd; restore after
	if _, err := execDelegate(t, "boot", row.ID); err != nil {
		t.Fatal(err)
	}
	return argv
}

// boot starts an Antigravity worker with --mode auto, on a spawn and on a
// resume, and leaves it out for an older agy or a mode the user saved: nobody
// watches the pane to answer an approval prompt (bug-9ebfb576).
func TestDelegateBoot_AntigravityAutoMode(t *testing.T) {
	const listed = "  --mode    Set the agent execution mode for this session (accept-edits, auto, plan)\n"
	for _, tt := range []struct {
		name, resume, help, settings string
		want                         bool
	}{
		{"spawn", "", listed, "", true},
		{"resume", "conv-1", listed, "", true},
		{"older agy", "", "  --model   Model\n", "", false},
		{"saved mode", "", listed, `{"agentMode":"plan"}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			agyUserHome(t, tt.settings, tt.help)
			argv := bootAgyWorker(t, session.Info{ResumeSession: tt.resume})
			at := slices.Index(argv, "--mode")
			if got := at >= 0 && argv[at+1] == "auto"; got != tt.want {
				t.Fatalf("--mode auto passed = %v, want %v (argv %q)", got, tt.want, argv)
			}
		})
	}
}

// boot opens the run's store to an Antigravity worker, on a spawn and on a
// resume. A read-only choice, in the run's flags or saved in the user's agy
// settings, leaves the grant out and keeps the folder's trust.
func TestDelegateBoot_AntigravityStoreGrant(t *testing.T) {
	const listed = "  --mode    Set the agent execution mode for this session (accept-edits, auto, plan)\n"
	for _, resume := range []string{"", "conv-1"} {
		for _, tt := range []struct {
			name, saved string
			flags       []string
			want        bool
		}{
			{"nothing chosen", "", nil, true},
			{"a read-only flag", "", []string{"--mode", "plan"}, false},
			{"a saved read-only mode", `{"agentMode":"plan"}`, nil, false},
			{"a saved sandbox", `{"enableTerminalSandbox":true}`, nil, false},
		} {
			t.Run(tt.name+" "+resume, func(t *testing.T) {
				agyUserHome(t, tt.saved, listed)
				argv := bootAgyWorker(t, session.Info{ResumeSession: resume, Flags: tt.flags})
				at := slices.Index(argv, "--settings")
				if at < 0 || !strings.Contains(argv[at+1], `"trustedWorkspaces"`) {
					t.Fatalf("argv %q: the worker's folder is not trusted", argv)
				}
				if got := strings.Contains(argv[at+1], `/.wipnote)"`); got != tt.want {
					t.Fatalf("store granted = %v, want %v (settings %s)", got, tt.want, argv[at+1])
				}
				if !tt.want && strings.Contains(argv[at+1], "permissions") {
					t.Fatalf("a read-only worker got rules: %s", argv[at+1])
				}
			})
		}
	}
}
