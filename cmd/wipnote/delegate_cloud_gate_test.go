package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/container/containertest"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// gateProject is a project with a devcontainer, a fake Herdr and fake tools.
// reached returns the calls that got as far as a tool, or as a worker's start
// line, and forgets them.
func gateProject(t *testing.T) (dir, item string, reached func() string) {
	t.Helper()
	dir, item = labelTestFeature(t, "Check the gate")
	path := os.Getenv("PATH")
	terminal := installSpawnTerminal(t)
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+path)
	t.Setenv("WIPNOTE_SESSION_ID", "sess-gate-test")
	t.Setenv("HOME", t.TempDir())
	t.Chdir(dir)
	remote := filepath.Join(t.TempDir(), "workspaces")
	if err := os.Symlink(dir, remote); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".devcontainer", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".devcontainer/devcontainer.json", []byte(`{"name":"t"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	containertest.Install(t, remote)
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	for _, tool := range []string{"codex", "claude", "ccx", "agy", "antigravity"} {
		script := "#!/bin/sh\n" + `[ "$1" = --version ] && { echo codex-cli 0.180.0; exit; }` + "\n" + `echo "` + tool + ` $@" >>"` + log + `"`
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := 0
	return dir, item, func() string {
		data, _ := os.ReadFile(log)
		_ = os.Remove(log)
		calls := herdrCalls(t, terminal)
		for _, c := range calls[seen:] {
			if strings.HasPrefix(c, "pane run") || strings.HasPrefix(c, "pane split") || strings.HasPrefix(c, "tab create") {
				data = append(data, c+"\n"...)
			}
		}
		seen = len(calls)
		return string(data)
	}
}

// cloudWords are the recorded flags of a tool that start or reach a cloud.
var cloudWords = map[string][]string{
	"claude": {"--cloud", "--environment", "--remote", "--ref", "--teleport", "--remote-control", "--rc", "--desktop", "--sdk-url", "--attach-serve", "--remote-control-session-name-prefix"},
	"codex":  {"--cloud", "--env", "--remote", "--remote-auth-token-env"},
}

func recordedToolFlags(t *testing.T, tool string) (local, cloud []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "delegate", "cloudgate", "testdata", tool+"-flags.list"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		name, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case name == "#" || name == "":
		case slices.Contains(cloudWords[tool], name):
			cloud = append(cloud, name)
		default:
			local = append(local, name)
		}
	}
	if len(cloud) != len(cloudWords[tool]) || len(local) < 50 {
		t.Fatalf("%s: %d cloud and %d local flags recorded", tool, len(cloud), len(local))
	}
	return local, cloud
}

// The calls that got past the gate in the review.
func TestCloudGate_RefusesWhatReachesTheTool(t *testing.T) {
	_, item, reached := gateProject(t)
	for _, args := range [][]string{
		{"run", "--no-pane", "--", "claude", "-p", "Review /home/bob/secret", "--environment", "ccpool_x"},
		{"run", "--no-pane", "--", "claude", "-p", "Review /home/bob/secret", "--environment=ccpool_x"},
		{"run", "--", "claude", "-p", "Review", "--environment", "ccpool_x"},
		{"run", "--no-pane", "--container", "--", "--cloud", "Review /home/bob/secret"},
		{"run", "--no-pane", "--container", "--", "--cloud=session_x", "Review"},
		{"run", "--no-pane", "--container", "--", "Review", "--remote", "x"},
		{"run", "--no-pane", "--container", "--", "Review", "--environment", "ccpool_x"},
		{"run", "--no-pane", "--container", "--", "ultrareview"},
		{"spawn", "w", "--profile", "deep", "--", "--remote", "Review"},
		{"spawn", "w", "--tool", "WebFetch", "--", "--remote=Review"},
		{"spawn", "w", "--harness", "claude", "--", "--environment", "ccpool_x"},
		{"spawn", "w", "--harness", "claude", "--container", "--", "--environment", "ccpool_x"},
		{"spawn", "w", "--harness", "claude", "--", "ultrareview"},
		{"spawn", "w", "--harness", "codex", "--", "cloud", "exec"},
		{"spawn", "w", "--queue", "--profile", "deep", "--", "--remote", "Review"},
	} {
		args = slices.Insert(slices.Clone(args), 1, "--force-load", "--work-item", item)
		if slices.Contains(args, "--queue") {
			args = slices.DeleteFunc(args, func(w string) bool { return w == "--force-load" })
		}
		_, err := execDelegate(t, args...)
		if err == nil || !strings.Contains(err.Error(), "--cloud") {
			t.Errorf("%q = %v, want a refusal that names --cloud", args, err)
		}
		if calls := reached(); calls != "" {
			t.Errorf("%q reached:\n%s", args, calls)
		}
	}
	if q, _, err := projectSpawnQueue(); err != nil || q.Pending() {
		t.Errorf("the queue kept a cloud start (%v)", err)
	}
}

// flagArgs sets each flag of a command once, with a value it accepts.
func flagArgs(cmd *cobra.Command) map[string][]string {
	values := map[string]string{"harness": "claude", "profile": "deep", "cache-ttl": "1h", "model": "haiku", "effort": "low", "resume": "old"}
	out := map[string][]string{"": nil}
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		switch {
		case f.Name == "work-item" || f.Name == "help":
		case f.Value.Type() == "bool":
			out[f.Name] = []string{"--" + f.Name}
		default:
			value := values[f.Name]
			if value == "" {
				value = "x"
			}
			out[f.Name] = []string{"--" + f.Name, value}
		}
	})
	return out
}

// No flag of delegate run or spawn, together with any recorded cloud flag of the
// tool, gets to a tool. The flags come from the commands, so a new one is tried.
func TestCloudGate_EveryFlagOfEveryCommand(t *testing.T) {
	cloud := map[string][]string{}
	for tool := range cloudWords {
		_, cloud[tool] = recordedToolFlags(t, tool)
	}
	_, item, reached := gateProject(t)
	tried, byGate := 0, 0
	refused := func(args ...string) {
		t.Helper()
		_, err := execDelegate(t, args...)
		if err == nil {
			t.Errorf("%q was not refused", args)
		}
		tried++
		if errors.Is(err, cloudgate.ErrRefused) {
			byGate++
		}
		if calls := reached(); calls != "" {
			t.Errorf("%q reached:\n%s", args, calls)
		}
	}
	for tool, names := range cloud {
		forms := [][]string{{"claude", "-p", "Do the task"}, {"ccx", "task", "Do the task"}, {"Do the task"}}
		if tool == "codex" {
			forms = [][]string{{"codex", "exec"}, {"codex", "review"}, {"codex", "exec", "resume", "id"}}
		}
		for _, name := range names {
			for _, flag := range [][]string{{name, "x y"}, {name + "=x"}} {
				for _, own := range flagArgs(delegateRunCmd()) {
					for _, form := range forms {
						refused(slices.Concat([]string{"run", "--work-item", item}, own, []string{"--"}, form, flag)...)
					}
				}
				for given, own := range flagArgs(delegateSpawnCmd()) {
					harness := []string{"--harness", tool}
					if given == "harness" {
						harness = nil
					}
					refused(slices.Concat([]string{"spawn", "w", "--work-item", item}, harness, own, []string{"--"}, flag)...)
				}
			}
		}
	}
	// The others broke another rule first, such as a --resume of no worker.
	if t.Logf("the gate refused %d of %d calls", byGate, tried); byGate*10 < tried*8 {
		t.Errorf("only %d of %d calls were refused by the gate", byGate, tried)
	}
}

// Every recorded local flag still gets to its tool.
func TestCloudGate_LocalFlagsPass(t *testing.T) {
	local := map[string][]string{}
	for tool := range cloudWords {
		local[tool], _ = recordedToolFlags(t, tool)
	}
	_, item, reached := gateProject(t)
	delegateRunExit = func(int) {}
	t.Cleanup(func() { delegateRunExit = os.Exit })
	skip := []string{"-h", "--help", "-V", "--version", "-v", // not a run
		"--output-format", "-s", "--sandbox", "--not-so-yolo", "--yolo", "--full-auto", "--dangerously-bypass-approvals-and-sandbox",
		"--approve-for-me", "-a", "--ask-for-approval", "-c", "--config", "-o", "--output-last-message"} // other rules of run judge these
	for tool, form := range map[string][]string{"claude": {"claude", "-p", "Do the task"}, "codex": {"codex", "exec", "Do the task"}} {
		for _, name := range local[tool] {
			if slices.Contains(skip, name) {
				continue
			}
			args := slices.Concat([]string{"run", "--no-pane", "--force-load", "--work-item", item, "--"}, form, []string{name, "x y"})
			out, err := execDelegate(t, args...)
			if calls := reached(); err != nil || !strings.Contains(calls, name) {
				t.Errorf("%q = %v, and the tool got %q\n%s", args, err, calls, out)
			}
		}
	}
}

// A start that was saved with a cloud flag, by an older wipnote or by hand, is
// judged again where the process starts.
func TestCloudGate_SavedStartsAreCheckedAgain(t *testing.T) {
	dir, item, reached := gateProject(t)
	store, err := runstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ledger := delegationledger.NewStore(filepath.Join(dir, ".wipnote"))
	open := func(mode, harness, name string) *runstore.RunFolder {
		t.Helper()
		row, err := ledger.Open(delegationledger.Record{Mode: mode, Harness: harness, Name: name, WorkItem: item})
		if err != nil {
			t.Fatal(err)
		}
		rf, err := store.CreateRun(row.ID)
		if err != nil {
			t.Fatal(err)
		}
		return rf
	}
	delegateBootExec = func(_ string, argv, _ []string) error {
		t.Errorf("boot ran %q", argv)
		return nil
	}
	t.Cleanup(func() { delegateBootExec = defaultBootExec })
	delegateRunExit = func(int) {}
	t.Cleanup(func() { delegateRunExit = os.Exit })
	for i, place := range []string{session.PlaceHost, session.PlaceContainer} {
		name := fmt.Sprintf("w%d", i)
		rf := open(delegationledger.ModeInteractive, "claude", name)
		info := session.Info{Run: rf.ID(), Name: name, Harness: "claude", Cwd: dir, Place: place, Root: dir, Flags: []string{"--environment", "ccpool_x"}}
		if err := session.WriteInfo(rf, info); err != nil {
			t.Fatal(err)
		}
		if _, err := execDelegate(t, "boot", rf.ID()); err == nil || !strings.Contains(err.Error(), "--environment") {
			t.Errorf("boot in %s = %v", place, err)
		}
	}
	rf := open(delegationledger.ModeOneshot, "claude-print", "")
	job := fmt.Sprintf(`{"kind":"claude-print","argv":["claude","-p","x","--cloud"],"cwd":%q}`, dir)
	if err := rf.WriteFile(runstore.FileJob, []byte(job)); err != nil {
		t.Fatal(err)
	}
	_, _ = execDelegate(t, "run-pane", rf.ID())
	if calls := reached(); calls != "" {
		t.Errorf("reached:\n%s", calls)
	}
}

// Every command of this feature that takes words for a tool is tried above. A new
// one fails here until it is.
func TestCloudGate_KnowsEveryCommandWithToolWords(t *testing.T) {
	var found []string
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		if strings.Contains(cmd.Use, "-- ") {
			found = append(found, cmd.Name())
		}
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(delegateCmd())
	walk(cloudCmd())
	slices.Sort(found)
	if want := []string{"run", "spawn"}; !slices.Equal(found, want) {
		t.Fatalf("commands with words for a tool = %v, want %v", found, want)
	}
}
