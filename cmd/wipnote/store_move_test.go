package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

func featureRecord(id, extra string) string {
	return "<article id=\"" + id + "\"" + extra + "></article>\n"
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// inRepoStoreProject is a repo with a tracked in-repo store, one runtime file,
// one unrelated staged change and one queued commit for an edited record.
func inRepoStoreProject(t *testing.T) externalProject {
	t.Helper()
	p := newExternalProject(t)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "t")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "t@example.invalid")
	}
	outbox := filepath.Join(p.base, "outbox.ndjson")
	saved := commitOutboxPath
	commitOutboxPath = func(string) (string, error) { return outbox, nil }
	t.Cleanup(func() { commitOutboxPath = saved })

	mustWrite(t, filepath.Join(p.code, ".wipnote/features/feat-11111111.html"), featureRecord("feat-11111111", ""))
	p.write(t, ".wipnote/config.json", "{}\n")
	extGit(t, p.code, "add", "-f", ".wipnote")
	extGit(t, p.code, "commit", "-q", "-m", "wipnote: create feat-11111111")
	p.write(t, ".wipnote/writer.lease.pid", "1\n")
	p.write(t, ".wipnote/features/feat-11111111.html", featureRecord("feat-11111111", " data-status=\"done\""))
	p.write(t, "other.go", "package main\n")
	extGit(t, p.code, "add", "other.go")
	// The edit above is queued for a commit, as a real write would be.
	if err := appendCommitIntent(p.code, []string{".wipnote/features/feat-11111111.html"}, "wipnote: update feat-11111111", "feat-11111111", "update"); err != nil {
		t.Fatal(err)
	}
	return p
}

// gitState is what a move must not change in a checkout: its HEAD, its index
// and what git status shows.
func gitState(t *testing.T, dir string) string {
	t.Helper()
	return extGit(t, dir, "rev-parse", "HEAD") + "\n" + extGit(t, dir, "ls-files", "--stage") + "\n" + extGit(t, dir, "status", "--porcelain")
}

// mustMove runs `wipnote store move`, with --untrack when untrack is set, and
// adds what it printed to out.
func mustMove(t *testing.T, out *bytes.Buffer, untrack bool) {
	t.Helper()
	if err := runStoreMove(out, false, untrack); err != nil {
		t.Fatalf("store move (untrack %v): %v\n%s", untrack, err, out)
	}
}

// stoppedMove runs `wipnote store move` where it must stop with an error, and
// returns the error text and what the command printed.
func stoppedMove(t *testing.T, untrack bool) string {
	t.Helper()
	var out bytes.Buffer
	err := runStoreMove(&out, false, untrack)
	if err == nil {
		t.Fatalf("store move (untrack %v) did not stop:\n%s", untrack, &out)
	}
	return fmt.Sprintf("%v\n%s", err, &out)
}

func TestStoreMove_CopiesAndLeavesTheProjectAlone(t *testing.T) {
	p := inRepoStoreProject(t)
	before := gitState(t, p.code)
	out, err := runCLI(t, "store", "move")
	if err != nil {
		t.Fatalf("store move: %v\n%s", err, out)
	}
	if !strings.Contains(out, "leave the project's git index as it is") {
		t.Errorf("the move does not say that the git index stays:\n%s", out)
	}
	root := paths.ShadowRootFor(p.code)
	if !paths.IsMovedStore(root) {
		t.Fatalf("%s is not marked as moved:\n%s", root, out)
	}
	if got := mustRead(t, filepath.Join(root, ".wipnote/features/feat-11111111.html")); got != featureRecord("feat-11111111", " data-status=\"done\"") {
		t.Errorf("the working-tree copy of the item was not moved: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".wipnote/writer.lease.pid")); err == nil {
		t.Error("a runtime pid file was copied")
	}
	// The moved store wins although the in-repo folder is still there.
	if owner := paths.StoreOwnerFor(p.code); owner != root {
		t.Errorf("StoreOwnerFor = %s, want the moved store %s", owner, root)
	}
	if now := gitState(t, p.code); now != before {
		t.Errorf("the move changed the project's git state:\n%s\nwas:\n%s", now, before)
	}
}

// The dry run lists the same steps as the real run, and changes nothing.
func TestStoreMove_DryRunPrintsTheStepsOfTheRealRun(t *testing.T) {
	steps := func(out string) string {
		var got []string
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "- ") {
				got = append(got, l)
			}
		}
		return strings.Join(got, "\n")
	}
	for _, untrack := range []bool{false, true} {
		p := inRepoStoreProject(t)
		for _, run := range []string{"first", "second"} {
			before := gitState(t, p.code)
			var dry, real bytes.Buffer
			if err := runStoreMove(&dry, true, untrack); err != nil {
				t.Fatal(err)
			}
			if now := gitState(t, p.code); now != before {
				t.Errorf("the dry run changed the project")
			}
			if run == "first" && paths.StoreOwnerFor(p.code) != p.code {
				t.Fatal("the dry run moved the store")
			}
			if !strings.Contains(dry.String(), "Nothing was changed.") {
				t.Errorf("the dry run does not say that nothing changed:\n%s", &dry)
			}
			mustMove(t, &real, untrack)
			if steps(dry.String()) == "" || steps(dry.String()) != steps(real.String()) {
				t.Errorf("untrack %v, %s run: the dry run lists\n%s\nthe real run\n%s", untrack, run, steps(dry.String()), steps(real.String()))
			}
		}
	}
}

func TestStoreMove_Refusals(t *testing.T) {
	p := newExternalProject(t)
	if out, err := runCLI(t, "store", "move"); err == nil || !strings.Contains(err.Error(), "no .wipnote/ store to move") {
		t.Fatalf("no store: err=%v\n%s", err, out)
	}
	p.write(t, ".wipnote", "not a folder\n")
	if out, err := runCLI(t, "store", "move"); err == nil || !strings.Contains(err.Error(), "no .wipnote/ store to move") {
		t.Fatalf("a plain file: err=%v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	p.store(t)
	if out, err := runCLI(t, "store", "move"); err == nil || !strings.Contains(err.Error(), "already in the app store") {
		t.Fatalf("app store: err=%v\n%s", err, out)
	}
}

// A project with an in-repo store and an older app store keeps both. The move
// refuses to fill a store that no move made.
func TestStoreMove_RefusesAnOlderAppStore(t *testing.T) {
	p := inRepoStoreProject(t)
	if _, _, err := paths.CreateExternalStore(p.code, paths.OriginInit, nil); err != nil {
		t.Fatal(err)
	}
	before := gitState(t, p.code)
	if got := stoppedMove(t, true); !strings.Contains(got, "already exists") {
		t.Errorf("the move does not name the older app store:\n%s", got)
	}
	if gitState(t, p.code) != before || paths.StoreOwnerFor(p.code) != p.code {
		t.Error("the refused move changed the project")
	}
}

// Only `wipnote store move` moves a store. An ordinary command and a harness
// launch leave an in-repo store, its folder and the git index as they are.
func TestInRepoStore_NoOtherCommandMovesIt(t *testing.T) {
	p := inRepoStoreProject(t)
	before := gitState(t, p.code)
	check := func(what string) {
		t.Helper()
		if owner := paths.StoreOwnerFor(p.code); owner != p.code {
			t.Errorf("%s moved the store to %s", what, owner)
		}
		if _, err := os.Stat(paths.ShadowRootFor(p.code)); err == nil {
			t.Errorf("%s made an app store beside the in-repo store", what)
		}
		if gitState(t, p.code) != before {
			t.Errorf("%s changed the project", what)
		}
	}
	if out, err := runCLI(t, "relevant", "nothing"); err != nil {
		t.Fatalf("relevant: %v\n%s", err, out)
	}
	check("an ordinary command")
	launch, _, err := buildRoot().Find([]string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if err := persistentPreRunE(launch, nil); err != nil {
		t.Fatal(err)
	}
	check("a launch")
}

// A bare .wipnote folder holds only runtime files, so it is no store. The move
// refuses it, and takes a real store below the repo's root instead of it.
func TestStoreMove_BareFolderIsNotAStore(t *testing.T) {
	p := newExternalProject(t)
	mustWrite(t, filepath.Join(p.code, ".wipnote/logs/run.txt"), "x\n")
	if out, err := runCLI(t, "store", "move", "--untrack"); err == nil || !strings.Contains(err.Error(), "no .wipnote/ store to move") {
		t.Fatalf("a bare folder: err=%v\n%s", err, out)
	}
	sub := filepath.Join(p.code, "sub")
	mustWrite(t, filepath.Join(sub, ".wipnote/features/feat-22222222.html"), featureRecord("feat-22222222", ""))
	t.Chdir(sub)
	var out bytes.Buffer
	mustMove(t, &out, true)
	root := paths.ShadowRootFor(p.code)
	if got := paths.MovedFrom(root); got != filepath.Join("sub", ".wipnote") {
		t.Errorf("the move took %s, want the store in sub", got)
	}
	if got := mustRead(t, filepath.Join(root, ".wipnote/features/feat-22222222.html")); got != featureRecord("feat-22222222", "") {
		t.Errorf("the record was not copied: %q", got)
	}
	if got := mustRead(t, filepath.Join(p.code, ".wipnote/logs/run.txt")); got != "x\n" {
		t.Errorf("the bare folder changed: %q", got)
	}
}

// Outside a repo folders below the project use the moved store, before and
// after --untrack renames the old folder.
func TestStoreMove_NonGitFolder(t *testing.T) {
	p := newExternalProject(t)
	old := filepath.Join(p.parent, ".wipnote")
	mustWrite(t, filepath.Join(old, "features/feat-33333333.html"), featureRecord("feat-33333333", ""))
	child := filepath.Join(p.parent, "notes")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(child)
	var out bytes.Buffer
	root := paths.ShadowRootFor(p.parent)
	for _, untrack := range []bool{false, true} {
		mustMove(t, &out, untrack)
		if paths.StoreOwnerFor(child) != root || !paths.IsMovedStore(root) {
			t.Fatalf("untrack %v: the folder below does not use the moved store:\n%s", untrack, &out)
		}
	}
	mustRead(t, filepath.Join(root, ".wipnote/features/feat-33333333.html"))
	if got := mustRead(t, filepath.Join(movedFolder(t, p.parent), "features/feat-33333333.html")); got != featureRecord("feat-33333333", "") {
		t.Errorf("the renamed folder lost the record: %q", got)
	}
}

// A store folder that is a symbolic link moves with its records.
func TestStoreMove_LinkedStoreFolderKeepsItsRecords(t *testing.T) {
	p := newExternalProject(t)
	real := filepath.Join(p.base, "realstore")
	mustWrite(t, filepath.Join(real, "features/feat-22222222.html"), featureRecord("feat-22222222", ""))
	if err := os.Symlink(real, filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	mustMove(t, &out, false)
	mustRead(t, filepath.Join(paths.ShadowRootFor(p.code), ".wipnote/features/feat-22222222.html"))
}

// The move does not follow a link inside the store. It stops before it copies
// anything and names each link.
func TestStoreMove_StopsAtLinksInsideTheStore(t *testing.T) {
	p := inRepoStoreProject(t)
	mustWrite(t, filepath.Join(p.base, "note.md"), "n\n")
	for _, name := range []string{"features/linked.html", "notes"} {
		if err := os.Symlink(filepath.Join(p.base, "note.md"), filepath.Join(p.code, ".wipnote", name)); err != nil {
			t.Fatal(err)
		}
	}
	got := stoppedMove(t, false)
	if !strings.Contains(got, filepath.Join("features", "linked.html")) || !strings.Contains(got, "notes") {
		t.Errorf("the move does not name both links:\n%s", got)
	}
	if paths.StoreOwnerFor(p.code) != p.code {
		t.Error("the store moved without its links")
	}
}

// changeBetweenPasses runs change after each pass of the copy.
func changeBetweenPasses(t *testing.T, change func(pass int)) {
	t.Helper()
	saved := storeMoveBetweenPasses
	storeMoveBetweenPasses = change
	t.Cleanup(func() { storeMoveBetweenPasses = saved })
}

// A file that is new, changed or gone while the copy runs is so in the app
// store too.
func TestStoreMove_CopyFollowsChangesDuringTheCopy(t *testing.T) {
	p := inRepoStoreProject(t)
	features := filepath.Join(p.code, ".wipnote/features")
	mustWrite(t, filepath.Join(features, "feat-22222222.html"), featureRecord("feat-22222222", ""))
	changeBetweenPasses(t, func(pass int) {
		if pass != 1 {
			return
		}
		mustWrite(t, filepath.Join(features, "feat-33333333.html"), featureRecord("feat-33333333", ""))
		mustWrite(t, filepath.Join(features, "feat-11111111.html"), "short\n")
		if err := os.Remove(filepath.Join(features, "feat-22222222.html")); err != nil {
			t.Fatal(err)
		}
	})
	var out bytes.Buffer
	mustMove(t, &out, false)
	moved := filepath.Join(paths.ShadowRootFor(p.code), ".wipnote/features")
	if got := mustRead(t, filepath.Join(moved, "feat-33333333.html")); got != featureRecord("feat-33333333", "") {
		t.Errorf("the new file was not copied: %q", got)
	}
	if got := mustRead(t, filepath.Join(moved, "feat-11111111.html")); got != "short\n" {
		t.Errorf("the changed file was not copied again: %q", got)
	}
	if _, err := os.Stat(filepath.Join(moved, "feat-22222222.html")); err == nil {
		t.Error("a record deleted during the copy is in the app store")
	}
}

// A store that changes on every pass stops the move, and no app store is made.
func TestStoreMove_StopsWhenTheStoreKeepsChanging(t *testing.T) {
	p := inRepoStoreProject(t)
	before := gitState(t, p.code)
	busy := filepath.Join(p.code, ".wipnote/features/feat-11111111.html")
	passes := 0
	changeBetweenPasses(t, func(pass int) {
		if passes++; passes > 20 {
			t.Fatal("the copy does not stop")
		}
		mustWrite(t, busy, fmt.Sprintf("version %d\n", pass))
	})
	if got := stoppedMove(t, false); !strings.Contains(got, filepath.Join("features", "feat-11111111.html")) {
		t.Errorf("the error does not name the file that keeps changing:\n%s", got)
	}
	if paths.StoreOwnerFor(p.code) != p.code {
		t.Error("an unfinished copy became the project's store")
	}
	mustWrite(t, busy, featureRecord("feat-11111111", " data-status=\"done\""))
	if now := gitState(t, p.code); now != before {
		t.Errorf("the stopped move changed the project:\n%s\nwas:\n%s", now, before)
	}
}

// A file that cannot be read stops the move and leaves no empty copy behind.
func TestCopyNewFile_FailureLeavesNoFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	if err := os.WriteFile(src, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := copyNewFile(src, dst); err == nil {
		t.Fatal("an unreadable file was copied")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("the failed copy left a file")
	}
}

// A temporary copy left by a stopped move is removed by a later move, unless
// it is young enough that another run may still be filling it.
func TestStoreMove_SweepsAStaleTempCopy(t *testing.T) {
	p := inRepoStoreProject(t)
	root := paths.ShadowRootFor(p.code)
	left := filepath.Join(filepath.Dir(root), ".tmp-"+filepath.Base(root)+"-123456")
	young := filepath.Join(filepath.Dir(root), ".tmp-another-project-654321")
	for _, d := range []string{left, young} {
		if err := os.MkdirAll(filepath.Join(d, ".wipnote"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stale := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(left, stale, stale); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	mustMove(t, &out, false)
	if _, err := os.Stat(left); err == nil {
		t.Error("the stale temporary copy is still there")
	}
	if _, err := os.Stat(young); err != nil {
		t.Errorf("the move removed a copy that another run may still be filling: %v", err)
	}
}

// The whole dry-run command writes nothing: no session, no registry entry, no
// lock file and nothing in the project.
func TestStoreMove_DryRunCommandWritesNothing(t *testing.T) {
	p := inRepoStoreProject(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(p.base, "home", "data")) // the registry
	t.Setenv("WIPNOTE_SESSION_ID", "11111111-1111-4111-8111-111111111111")
	before := snapshotTree(t, p.base)
	for _, args := range [][]string{{"store", "move", "--dry-run"}, {"store", "move", "--dry-run", "--untrack"}} {
		if out, err := runCLI(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		after := snapshotTree(t, p.base)
		for path, body := range after {
			if before[path] != body {
				t.Errorf("%v wrote %s", args, path)
			}
		}
		if len(after) < len(before) {
			t.Errorf("%v removed a file", args)
		}
	}
}

// Inside the app store's own folders there is no project to move. The live
// store there stays where it is.
func TestStoreMove_RefusesInsideTheAppStore(t *testing.T) {
	p := inRepoStoreProject(t)
	var out bytes.Buffer
	mustMove(t, &out, false)
	root := paths.ShadowRootFor(p.code)
	before := gitState(t, root)
	for _, dir := range []string{root, filepath.Join(root, ".wipnote", "features"), paths.ProjectsDir()} {
		t.Chdir(dir)
		for _, untrack := range []bool{false, true} {
			if got := stoppedMove(t, untrack); !strings.Contains(got, "run it in the project") {
				t.Errorf("in %s, untrack %v: the error does not say where to run it:\n%s", dir, untrack, got)
			}
			mustRead(t, filepath.Join(root, ".wipnote/features/feat-11111111.html"))
		}
	}
	if now := gitState(t, root); now != before {
		t.Errorf("a refused move changed the app store:\n%s\nwas:\n%s", now, before)
	}
}
