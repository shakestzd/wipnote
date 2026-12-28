package main

import (
	"path/filepath"
	"slices"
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

// bootAgyWorker boots an Antigravity worker ("" resumes nothing) and returns
// the launcher argv boot would exec.
func bootAgyWorker(t *testing.T, resume string) []string {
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
	if err := session.WriteInfo(rf, session.Info{Run: row.ID, Name: "w1", Harness: "antigravity", Cwd: dir, ResumeSession: resume}); err != nil {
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
			argv := bootAgyWorker(t, tt.resume)
			at := slices.Index(argv, "--mode")
			if got := at >= 0 && argv[at+1] == "auto"; got != tt.want {
				t.Fatalf("--mode auto passed = %v, want %v (argv %q)", got, tt.want, argv)
			}
		})
	}
}
