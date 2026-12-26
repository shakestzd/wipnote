package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func writeGuardFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// openWorker records an open run named name whose checkout is worktreeDir.
func openWorker(t *testing.T, root, name, worktreeDir string) string {
	t.Helper()
	ledger := delegationledger.NewStore(filepath.Join(root, ".wipnote"))
	rec, err := ledger.Open(delegationledger.Record{Mode: delegationledger.ModeInteractive,
		Harness: "claude", Name: name, Link: "tag", Host: "host"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := runstore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, filepath.Join(store.Root(), "runs", rec.ID, runstore.FileSession),
		`{"run":"`+rec.ID+`","worktree":"`+worktreeDir+`"}`)
	return rec.ID
}

func TestWorktreeGuards(t *testing.T) {
	root := t.TempDir()
	wipnoteDir := filepath.Join(root, ".wipnote")
	writeGuardFile(t, filepath.Join(wipnoteDir, "features", "feat-aaaaaaa1.html"),
		`<article id="feat-aaaaaaa1" data-type="feature" data-status="in-progress" data-track-id="trk-ddddddd1"></article>`)
	writeGuardFile(t, filepath.Join(wipnoteDir, "features", "feat-aaaaaaa2.html"),
		`<article id="feat-aaaaaaa2" data-type="feature" data-status="done"></article>`)
	held := filepath.Join(root, ".claude", "worktrees", "held")
	if err := os.MkdirAll(held, 0o755); err != nil {
		t.Fatal(err)
	}
	openWorker(t, root, "clean-guard", held)
	stopped := filepath.Join(root, ".claude", "worktrees", "stopped")
	run := openWorker(t, root, "gone-worker", stopped)
	if err := delegationledger.NewStore(wipnoteDir).Close(run,
		delegationledger.CloseInfo{Reason: delegationledger.EndStop}); err != nil {
		t.Fatal(err)
	}

	g, err := worktreeGuards(wipnoteDir)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"feat-aaaaaaa1": "in-progress", "trk-ddddddd1": "in-progress", "feat-aaaaaaa2": ""} {
		if got := g.ItemStatus(id); got != want {
			t.Errorf("ItemStatus(%s) = %q, want %q", id, got, want)
		}
	}
	if got := g.WorkerHolding(held); got != "clean-guard" {
		t.Errorf("WorkerHolding(held) = %q, want clean-guard", got)
	}
	if err := os.MkdirAll(held+"-other", 0o755); err != nil {
		t.Fatal(err)
	}
	if got := g.WorkerHolding(held + "-other"); got != "" {
		t.Errorf("WorkerHolding(other) = %q, want none", got)
	}
	if err := os.MkdirAll(stopped, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := g.WorkerHolding(stopped); got != "" {
		t.Errorf("WorkerHolding(stopped) = %q, want none", got)
	}
}

// The command must pass the lookups through: an in-progress item's lane
// survives clean --yes after main advances, and the output says why.
func TestWorktreeCleanCmd_KeepsInProgressLane(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.email=t@example.com",
			"-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "one")
	lane := filepath.Join(root, ".claude", "worktrees", "feat-aaaaaaa1")
	git("worktree", "add", "-q", "-b", "feature/feat-aaaaaaa1", lane)
	git("commit", "-q", "--allow-empty", "-m", "two")
	writeGuardFile(t, filepath.Join(root, ".wipnote", "features", "feat-aaaaaaa1.html"),
		`<article id="feat-aaaaaaa1" data-type="feature" data-status="in-progress"></article>`)
	writeGuardFile(t, filepath.Join(root, ".git", "info", "exclude"), ".wipnote/\n.claude/\n")
	t.Chdir(root)
	old := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = old })

	out := &bytes.Buffer{}
	cmd := worktreeCleanCmd()
	cmd.SetOut(out)
	cmd.SetArgs([]string{"--yes"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "feat-aaaaaaa1 is in progress") {
		t.Errorf("output lacks the reason:\n%s", out)
	}
	if _, err := os.Stat(lane); err != nil {
		t.Errorf("lane removed: %v", err)
	}
}

func guardItem(t *testing.T, wipnoteDir, id, status string) {
	t.Helper()
	writeGuardFile(t, filepath.Join(wipnoteDir, "features", id+".html"),
		`<article id="`+id+`" data-type="feature" data-status="`+status+`"></article>`)
}

func wantGuardError(t *testing.T, wipnoteDir, mention string) {
	t.Helper()
	if _, err := worktreeGuards(wipnoteDir); err == nil || !strings.Contains(err.Error(), mention) {
		t.Errorf("err = %v, want one naming %q", err, mention)
	}
}

func TestWorktreeGuards_RefusesItemFileItCannotParse(t *testing.T) {
	wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
	writeGuardFile(t, filepath.Join(wipnoteDir, "bugs", "bug-aaaaaaa1.html"), "<<<<<<< HEAD\n")
	wantGuardError(t, wipnoteDir, "bug-aaaaaaa1.html")
}

func TestWorktreeGuards_UnfinishedStatuses(t *testing.T) {
	wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
	want := map[string]string{"todo": "todo", "blocked": "blocked", "in-progress": "in-progress",
		"stale": "stale", "done": "", "completed": "", "archived": "", "abandoned": ""}
	ids := map[string]string{}
	for status := range want {
		ids[status] = "feat-" + strings.Repeat("0", 7) + string(rune('a'+len(ids)))
		guardItem(t, wipnoteDir, ids[status], status)
	}
	g, err := worktreeGuards(wipnoteDir)
	if err != nil {
		t.Fatal(err)
	}
	for status, expect := range want {
		if got := g.ItemStatus(ids[status]); got != expect {
			t.Errorf("ItemStatus of a %s item = %q, want %q", status, got, expect)
		}
	}
}

// runFile writes one file into the run folder of run.
func runFile(t *testing.T, root, run, name, body string) {
	t.Helper()
	store, err := runstore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, filepath.Join(store.Root(), "runs", run, name), body)
}

func openOneshot(t *testing.T, root string) string {
	t.Helper()
	rec, err := delegationledger.NewStore(filepath.Join(root, ".wipnote")).Open(delegationledger.Record{
		Mode: delegationledger.ModeOneshot, Harness: "codex", Link: "tag", Host: "host"})
	if err != nil {
		t.Fatal(err)
	}
	return rec.ID
}

func TestWorktreeGuards_RunWithoutSessionData(t *testing.T) {
	root := t.TempDir()
	wipnoteDir := filepath.Join(root, ".wipnote")
	held := t.TempDir()
	run := openOneshot(t, root)
	wantGuardError(t, wipnoteDir, run) // no run folder at all
	runFile(t, root, run, runstore.FileJob, `{"cwd":"`+held+`"}`)
	wantGuardError(t, wipnoteDir, run)                            // no argv, so its folder flags are unknown
	for _, cwd := range []string{"", `,"cwd":""`, `,"cwd":"."`} { // the folder it runs in is unknown
		runFile(t, root, run, runstore.FileJob, `{"argv":["codex","exec","fix"]`+cwd+`}`)
		wantGuardError(t, wipnoteDir, run)
	}
	runFile(t, root, run, runstore.FileJob, `{"argv":["codex","exec","fix"],"cwd":"`+held+`"}`)
	g, err := worktreeGuards(wipnoteDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.WorkerHolding(held); got != run {
		t.Errorf("WorkerHolding = %q, want %s from job.json", got, run)
	}
	runFile(t, root, run, runstore.FileSession, "{broken")
	wantGuardError(t, wipnoteDir, run)
	runFile(t, root, run, runstore.FileSession, "{}")
	runFile(t, root, run, runstore.FileJob, "{}")
	wantGuardError(t, wipnoteDir, run)
}

func TestWorktreeGuards_RefusesInvalidLedgerRow(t *testing.T) {
	root := t.TempDir()
	wipnoteDir := filepath.Join(root, ".wipnote")
	run := openOneshot(t, root)
	runFile(t, root, run, runstore.FileJob, `{"argv":["codex","exec","fix"],"cwd":"`+root+`"}`)
	path := delegationledger.NewStore(wipnoteDir).Path()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, path, strings.Replace(string(body), `data-mode="oneshot"`, `data-mode="bogus"`, 1))
	wantGuardError(t, wipnoteDir, "dlg-")
	if recs, err := delegationledger.NewStore(wipnoteDir).ReadAll(); err != nil || len(recs) != 0 {
		t.Errorf("ReadAll = %v, %v; other readers still skip the bad row", recs, err)
	}
}

// Two spellings of one folder, as on a case-insensitive disk.
func TestWorktreeGuards_ComparesFolderIdentity(t *testing.T) {
	root := t.TempDir()
	held := filepath.Join(root, "held")
	if err := os.MkdirAll(held, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "HELD")
	if _, err := os.Stat(other); err != nil {
		t.Skip("case-sensitive filesystem")
	}
	openWorker(t, root, "shouty", other)
	g, err := worktreeGuards(filepath.Join(root, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.WorkerHolding(held); got != "shouty" {
		t.Errorf("WorkerHolding = %q, want shouty", got)
	}
}

// guardRepo is a temp repo with a store and the clean, merged worktree wt,
// made the current project.
func guardRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "one"},
		{"worktree", "add", "-q", "-b", "scratch", filepath.Join(root, "wt")},
		{"commit", "-q", "--allow-empty", "-m", "two"}} {
		full := append([]string{"-C", root, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	writeGuardFile(t, filepath.Join(root, ".git", "info", "exclude"), ".wipnote/\nwt/\nnotes.log\n")
	// An item folder makes .wipnote/ a store; an empty one is a stray folder.
	if err := os.MkdirAll(filepath.Join(root, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	old := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = old })
	return root
}

func runWorktreeCmd(cmd *cobra.Command, args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{}, args...)) // nil would read the test binary's own
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

func TestWorktreeCleanCmd_RefusesOnBadItemFile(t *testing.T) {
	root := guardRepo(t)
	writeGuardFile(t, filepath.Join(root, ".wipnote", "features", "feat-aaaaaaa1.html"), "not an item")
	_, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes")
	if err == nil || !strings.Contains(err.Error(), "feat-aaaaaaa1.html") {
		t.Errorf("err = %v, want one naming the file", err)
	}
	if _, err := os.Stat(filepath.Join(root, "wt")); err != nil {
		t.Errorf("worktree removed: %v", err)
	}
}

func TestWorktreeListCmd_WarnsOnBadItemFile(t *testing.T) {
	root := guardRepo(t)
	writeGuardFile(t, filepath.Join(root, ".wipnote", "features", "feat-aaaaaaa1.html"), "not an item")
	out, warn, err := runWorktreeCmd(worktreeListCmd())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "REMOVABLE") {
		t.Fatalf("want a header and both worktrees:\n%s", out)
	}
	for _, l := range lines[1:] {
		if !strings.Contains(l, "unknown") {
			t.Errorf("removable not unknown: %s", l)
		}
	}
	if !strings.Contains(warn, "Warning:") || !strings.Contains(warn, "feat-aaaaaaa1.html") {
		t.Errorf("warning = %q", warn)
	}
}

func TestWorktreeCleanCmd_ArchivesIgnoredFilesInStore(t *testing.T) {
	root := guardRepo(t)
	writeGuardFile(t, filepath.Join(root, "wt", "notes.log"), "keep me")
	out, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes")
	if err != nil {
		t.Fatal(err)
	}
	found, _ := filepath.Glob(filepath.Join(root, ".wipnote", "archive", "worktrees", "wt-*.tar.gz"))
	if len(found) != 1 || !strings.Contains(out, filepath.Base(found[0])) {
		t.Errorf("archives = %v, output:\n%s", found, out)
	}
}

func TestWorktreeGuards_RefusesItemWhoseIDIsNotItsFileName(t *testing.T) {
	for _, id := range []string{"", "feat-bbbbbbb2"} {
		wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
		writeGuardFile(t, filepath.Join(wipnoteDir, "features", "feat-aaaaaaa1.html"),
			`<article id="`+id+`" data-status="in-progress"></article>`)
		wantGuardError(t, wipnoteDir, "feat-aaaaaaa1.html")
	}
}

func TestWorktreeGuards_RefusesRowWithoutRunID(t *testing.T) {
	root := t.TempDir()
	wipnoteDir := filepath.Join(root, ".wipnote")
	run := openOneshot(t, root)
	runFile(t, root, run, runstore.FileJob, `{"argv":["codex","exec","fix"],"cwd":"`+root+`"}`)
	path := delegationledger.NewStore(wipnoteDir).Path()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, path, strings.Replace(string(body), `data-run-id=`, `data-run=`, 1))
	wantGuardError(t, wipnoteDir, "invalid rows")
}

func TestWorktreeGuards_KeepsTrackOfAnyUnfinishedItem(t *testing.T) {
	wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
	for id, st := range map[string][2]string{"feat-aaaaaaa1": {"todo", "trk-ddddddd1"},
		"feat-aaaaaaa2": {"done", "trk-ddddddd2"}} {
		writeGuardFile(t, filepath.Join(wipnoteDir, "features", id+".html"),
			`<article id="`+id+`" data-status="`+st[0]+`" data-track-id="`+st[1]+`"></article>`)
	}
	g, err := worktreeGuards(wipnoteDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.ItemStatus("trk-ddddddd1"); got != "todo" {
		t.Errorf("track of a todo item = %q, want todo", got)
	}
	if got := g.ItemStatus("trk-ddddddd2"); got != "" {
		t.Errorf("track of done items = %q, want none", got)
	}
}

func TestWorktreeGuards_UnresolvedPathKeeps(t *testing.T) {
	root := t.TempDir()
	there := filepath.Join(root, "there")
	if err := os.MkdirAll(there, 0o755); err != nil {
		t.Fatal(err)
	}
	openWorker(t, root, "lost", filepath.Join(root, "missing"))
	g, err := worktreeGuards(filepath.Join(root, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.WorkerHolding(there); got != "lost" {
		t.Errorf("unresolved worker folder: holder = %q, want lost", got)
	}
}

// An empty id equals the name of a file called ".html".
func TestWorktreeGuards_RefusesEmptyIDInNamelessFile(t *testing.T) {
	wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
	path := filepath.Join(wipnoteDir, "bugs", ".html")
	writeGuardFile(t, path, `<article id="" data-status="in-progress"></article>`)
	wantGuardError(t, wipnoteDir, path)
}

// codex exec -C DIR works in DIR, wherever the job itself was started.
func TestWorktreeGuards_OneshotSentToAnotherFolder(t *testing.T) {
	for _, flags := range []string{`"-C","held"`, `"--cd","held"`, `"--cd=held"`, `"--add-dir","held"`} {
		root := t.TempDir()
		held := filepath.Join(root, "held")
		if err := os.MkdirAll(held, 0o755); err != nil {
			t.Fatal(err)
		}
		run := openOneshot(t, root)
		runFile(t, root, run, runstore.FileJob, `{"argv":["codex","exec",`+flags+`,"fix it"],"cwd":"`+root+`"}`)
		g, err := worktreeGuards(filepath.Join(root, ".wipnote"))
		if err != nil {
			t.Fatal(err)
		}
		if got := g.WorkerHolding(held); got != run {
			t.Errorf("%s: WorkerHolding = %q, want %s", flags, got, run)
		}
	}
}

func TestWorktreeGuards_RefusesLedgerWithoutItsTable(t *testing.T) {
	wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
	for _, body := range []string{"", "<html><body></body></html>", "<!-- data-delegation-ledger -->",
		`<table data-delegation-ledger-broken="true"><tbody></tbody></table>`} {
		writeGuardFile(t, delegationledger.NewStore(wipnoteDir).Path(), body)
		wantGuardError(t, wipnoteDir, "delegations")
	}
}

// --project-dir can name another project, whose store says nothing about the
// worktrees of the repo being cleaned.
func TestWorktreeCleanCmd_RefusesAnotherProjectsStore(t *testing.T) {
	other := guardRepo(t)
	root := guardRepo(t)
	projectDirFlag = other
	_, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes")
	if err == nil || !strings.Contains(err.Error(), "serves the main checkout") {
		t.Errorf("err = %v, want a refusal", err)
	}
	if _, err := os.Stat(filepath.Join(root, "wt")); err != nil {
		t.Errorf("worktree removed: %v", err)
	}
}

// A linked worktree can hold an older copy of an in-repo store, where the live
// item is absent. It must not answer for the item, and it must not hide that
// the main checkout has no store of its own.
func TestWorktreeCleanCmd_RefusesALinkedWorktreesStore(t *testing.T) {
	for name, mainHasStore := range map[string]bool{"main has the store": true, "main has none": false} {
		root := guardRepo(t)
		linked := filepath.Join(root, "older")
		if out, err := exec.Command("git", "-C", root, "worktree", "add", "-q", "--detach", linked).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		guardItem(t, filepath.Join(linked, ".wipnote"), "feat-bbbbbbb1", "done")
		if !mainHasStore {
			if err := os.RemoveAll(filepath.Join(root, ".wipnote")); err != nil {
				t.Fatal(err)
			}
		}
		projectDirFlag = linked
		_, _, err := runWorktreeCmd(worktreeCleanCmd(), "--yes")
		if err == nil || !strings.Contains(err.Error(), "main checkout") {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
		if _, err := os.Stat(filepath.Join(root, "wt")); err != nil {
			t.Errorf("%s: worktree removed: %v", name, err)
		}
	}
}

// A claude run in a pane has a session record, and its flags can still send it
// to other folders.
func TestWorktreeGuards_SessionSentToAnotherFolder(t *testing.T) {
	root := t.TempDir()
	held := filepath.Join(root, "held")
	if err := os.MkdirAll(held, 0o755); err != nil {
		t.Fatal(err)
	}
	run := openWorker(t, root, "adder", t.TempDir())
	runFile(t, root, run, runstore.FileSession, `{"cwd":"`+t.TempDir()+`","args":["--add-dir","`+held+`"]}`)
	g, err := worktreeGuards(filepath.Join(root, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.WorkerHolding(held); got != "adder" {
		t.Errorf("WorkerHolding = %q, want adder", got)
	}
}
