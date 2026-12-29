package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

var movedFolderName = regexp.MustCompile(`^\.wipnote\.moved-\d{8}T\d{6}\.\d{9}Z$`)

// movedFolder is the one renamed store folder in dir.
func movedFolder(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, e := range entries {
		if movedFolderName.MatchString(e.Name()) {
			found = append(found, filepath.Join(dir, e.Name()))
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s holds %d renamed store folders, want 1", dir, len(found))
	}
	return found[0]
}

// --untrack stages the removal, commits nothing and keeps every file in a
// renamed folder that git status does not show.
func TestStoreMoveUntrack_StagesTheRemovalAndRenamesTheFolder(t *testing.T) {
	p := inRepoStoreProject(t)
	head := extGit(t, p.code, "rev-parse", "HEAD")
	out, err := runCLI(t, "store", "move", "--untrack")
	if err != nil {
		t.Fatalf("store move --untrack: %v\n%s", err, out)
	}
	if now := extGit(t, p.code, "rev-parse", "HEAD"); now != head {
		t.Errorf("--untrack committed to the project: %s -> %s", head, now)
	}
	want := "D\t.wipnote/config.json\nD\t.wipnote/features/feat-11111111.html\nA\tother.go"
	if staged := extGit(t, p.code, "diff", "--cached", "--name-status"); staged != want {
		t.Errorf("staged:\n%s\nwant:\n%s", staged, want)
	}
	if status := extGit(t, p.code, "status", "--porcelain"); strings.Contains(status, "??") {
		t.Errorf("git status shows an untracked folder:\n%s", status)
	}
	if _, err := os.Lstat(filepath.Join(p.code, ".wipnote")); err == nil {
		t.Error("the old folder still has its old name")
	}
	kept := movedFolder(t, p.code)
	for rel, body := range map[string]string{
		"config.json":                 "{}\n",
		"writer.lease.pid":            "1\n",
		"features/feat-11111111.html": featureRecord("feat-11111111", " data-status=\"done\""),
	} {
		if got := mustRead(t, filepath.Join(kept, rel)); got != body {
			t.Errorf("the renamed folder's %s = %q, want %q", rel, got, body)
		}
	}
	for _, say := range []string{kept, "look at it before you delete it", "staged", "commit it", "run `wipnote store move` again"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(say)) {
			t.Errorf("the output does not say %q:\n%s", say, out)
		}
	}
	// A commit from before the move puts the folder back. The store stays put.
	extGit(t, p.code, "commit", "-q", "-m", "stop tracking")
	extGit(t, p.code, "checkout", "-q", "HEAD~1")
	mustRead(t, filepath.Join(p.code, ".wipnote/config.json"))
	if owner := paths.StoreOwnerFor(p.code); owner != paths.ShadowRootFor(p.code) {
		t.Errorf("on an old commit StoreOwnerFor = %s, want the moved store", owner)
	}
}

// git refuses when a staged version is in neither HEAD nor the file. The
// command then changes nothing, also not by a first move, and prints why.
func TestStoreMoveUntrack_StopsWhenGitRefuses(t *testing.T) {
	p := inRepoStoreProject(t)
	rel := ".wipnote/features/feat-11111111.html"
	p.write(t, rel, "staged only\n")
	extGit(t, p.code, "add", rel)
	p.write(t, rel, "on disk\n")
	before := gitState(t, p.code)
	if got := stoppedMove(t, true); !strings.Contains(got, "staged content different") || !strings.Contains(got, rel) {
		t.Errorf("git's reason is missing:\n%s", got)
	}
	if now := gitState(t, p.code); now != before {
		t.Errorf("the refused run changed the project:\n%s\nwas:\n%s", now, before)
	}
	if paths.StoreOwnerFor(p.code) != p.code {
		t.Error("the refused run moved the store")
	}
	if got := mustRead(t, filepath.Join(p.code, rel)); got != "on disk\n" {
		t.Errorf("the record changed: %q", got)
	}
}

// A sparse checkout that leaves the store out stops the run, and git's index
// keeps every entry.
func TestStoreMoveUntrack_StopsAtASparseCheckout(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	mustWrite(t, filepath.Join(p.code, "src/a.go"), "package src\n")
	extGit(t, p.code, "add", "src/a.go")
	extGit(t, p.code, "commit", "-q", "-m", "src")
	var out bytes.Buffer
	mustMove(t, &out, false)
	extGit(t, p.code, "sparse-checkout", "set", "--cone", "src")
	before := gitState(t, p.code)
	if got := stoppedMove(t, true); !strings.Contains(got, "sparse") {
		t.Errorf("the run does not name the sparse checkout:\n%s", got)
	}
	if now := gitState(t, p.code); now != before {
		t.Errorf("the stopped run changed the project:\n%s\nwas:\n%s", now, before)
	}
}

// The path is no pattern: a store in s[ab] leaves the one in sa tracked.
func TestStoreMoveUntrack_TakesThePathLiterally(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "rm", "-r", "-q", "--cached", ".wipnote")
	if err := os.RemoveAll(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	mine, other := "s[ab]/.wipnote/features/feat-22222222.html", "sa/.wipnote/features/feat-33333333.html"
	for _, rel := range []string{mine, other} {
		mustWrite(t, filepath.Join(p.code, rel), "x\n")
	}
	extGit(t, p.code, "add", "-f", ".")
	extGit(t, p.code, "commit", "-q", "-m", "two stores")
	t.Chdir(filepath.Join(p.code, "s[ab]"))
	var out bytes.Buffer
	mustMove(t, &out, true)
	if got := extGit(t, p.code, "diff", "--cached", "--name-status"); got != "D\t"+mine {
		t.Errorf("staged %q, want only the removal of %s", got, mine)
	}
	if status := extGit(t, p.code, "status", "--porcelain"); strings.Contains(status, "??") {
		t.Errorf("git status shows the renamed folder:\n%s", status)
	}
}

// When the rename fails the folder stays where it is and the error says that
// the removal is staged. A later run finishes the rename.
func TestStoreMoveUntrack_FailedRenameLeavesTheFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	p := inRepoStoreProject(t)
	if err := os.Chmod(p.code, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p.code, 0o755) })
	got := stoppedMove(t, true)
	if !strings.Contains(got, "rename") || !strings.Contains(got, "staged") {
		t.Errorf("the error does not say what happened:\n%s", got)
	}
	mustRead(t, filepath.Join(p.code, ".wipnote/config.json"))
	if tracked := extGit(t, p.code, "ls-files", "--", ".wipnote"); tracked != "" {
		t.Errorf("the index step did not come first:\n%s", tracked)
	}
	if err := os.Chmod(p.code, 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	mustMove(t, &out, true)
	mustRead(t, filepath.Join(movedFolder(t, p.code), "config.json"))
}

// A store folder that a link takes out of the checkout is refused, and the
// folder the link leads to stays as it is.
func TestStoreMoveUntrack_RefusesALinkOutOfTheCheckout(t *testing.T) {
	t.Run("the store folder", func(t *testing.T) {
		p := newExternalProject(t)
		outside := filepath.Join(p.base, "outside")
		mustWrite(t, filepath.Join(outside, "features/feat-22222222.html"), "x\n")
		if err := os.Symlink(outside, filepath.Join(p.code, ".wipnote")); err != nil {
			t.Fatal(err)
		}
		if got := stoppedMove(t, true); !strings.Contains(got, outside) {
			t.Errorf("the error does not name where the link leads:\n%s", got)
		}
		if paths.StoreOwnerFor(p.code) != p.code {
			t.Error("the refused run moved the store")
		}
		mustRead(t, filepath.Join(p.code, ".wipnote/features/feat-22222222.html"))
	})
	t.Run("a parent folder", func(t *testing.T) {
		p := newExternalProject(t)
		sub, outside := filepath.Join(p.code, "sub"), filepath.Join(p.base, "outside")
		mustWrite(t, filepath.Join(sub, ".wipnote/features/feat-22222222.html"), "x\n")
		t.Chdir(sub)
		var out bytes.Buffer
		mustMove(t, &out, false)
		t.Chdir(p.code)
		if err := os.Rename(sub, outside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, sub); err != nil {
			t.Fatal(err)
		}
		if got := stoppedMove(t, true); !strings.Contains(got, outside) {
			t.Errorf("the error does not name where the link leads:\n%s", got)
		}
		mustRead(t, filepath.Join(outside, ".wipnote/features/feat-22222222.html"))
	})
}

// A moved_from value that points outside the project is refused.
func TestStoreMove_MovedFromCannotLeaveTheProject(t *testing.T) {
	p := inRepoStoreProject(t)
	var out bytes.Buffer
	mustMove(t, &out, false)
	pf := filepath.Join(paths.ShadowRootFor(p.code), paths.ProjectFileName)
	body := strings.Replace(mustRead(t, pf), `"moved_from": ".wipnote"`, `"moved_from": "../victim/.wipnote"`, 1)
	if !strings.Contains(body, "victim") {
		t.Fatalf("setup: unexpected project file:\n%s", body)
	}
	mustWrite(t, pf, body)
	mustWrite(t, filepath.Join(p.parent, "victim/.wipnote/keep.txt"), "keep\n")
	if got := stoppedMove(t, true); !strings.Contains(got, "moved_from") {
		t.Errorf("the error does not name the value:\n%s", got)
	}
	mustRead(t, filepath.Join(p.parent, "victim/.wipnote/keep.txt"))
}

// From a linked worktree --untrack changes that worktree only. Its extra
// record reaches the app store.
func TestStoreMoveUntrack_ActsOnTheWorktreeItRunsIn(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "wt", wt)
	mustWrite(t, filepath.Join(wt, ".wipnote/features/feat-44444444.html"), featureRecord("feat-44444444", ""))
	before := gitState(t, p.code)
	t.Chdir(wt)
	var out bytes.Buffer
	mustMove(t, &out, true)
	if now := gitState(t, p.code); now != before {
		t.Errorf("the run in the worktree changed the main checkout:\n%s\nwas:\n%s", now, before)
	}
	if tracked := extGit(t, wt, "ls-files", "--", ".wipnote"); tracked != "" {
		t.Errorf("the worktree still tracks the store:\n%s", tracked)
	}
	if status := extGit(t, wt, "status", "--porcelain"); strings.Contains(status, "??") {
		t.Errorf("git status in the worktree shows the renamed folder:\n%s", status)
	}
	mustRead(t, filepath.Join(movedFolder(t, wt), "features/feat-44444444.html"))
	if got := mustRead(t, filepath.Join(paths.ShadowRootFor(p.code), ".wipnote/features/feat-44444444.html")); got != featureRecord("feat-44444444", "") {
		t.Errorf("the worktree's record is not in the app store: %q", got)
	}
}

// A submodule is another repository. A run inside it moves the project's store
// and leaves the submodule's own store alone.
func TestStoreMoveUntrack_SubmoduleIsLeftAlone(t *testing.T) {
	p := inRepoStoreProject(t)
	lib := filepath.Join(p.base, "lib")
	mustWrite(t, filepath.Join(lib, ".wipnote/features/feat-dddddddd.html"), featureRecord("feat-dddddddd", ""))
	extGit(t, lib, "init", "-q", "-b", "main")
	extGit(t, lib, "add", "-f", ".")
	extGit(t, lib, "commit", "-q", "-m", "lib store")
	extGit(t, p.code, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "vendor/lib")
	sub := filepath.Join(p.code, "vendor", "lib")
	before := gitState(t, sub)
	t.Chdir(sub)
	var out bytes.Buffer
	mustMove(t, &out, true)
	if !paths.IsMovedStore(paths.ShadowRootFor(p.code)) {
		t.Fatalf("the project's store was not moved:\n%s", &out)
	}
	if now := gitState(t, sub); now != before {
		t.Errorf("the run changed the submodule:\n%s\nwas:\n%s", now, before)
	}
	mustRead(t, filepath.Join(sub, ".wipnote/features/feat-dddddddd.html"))
	if got := out.String(); !strings.Contains(got, filepath.Join(sub, ".wipnote")) || !strings.Contains(got, "did not move it") {
		t.Errorf("no notice names the submodule's store:\n%s", got)
	}
}

// The command does not say that the renamed folder can go. It names the files
// that differ from the app store's and the files that were not copied, also
// those that a copy skips in silence.
func TestStoreMoveUntrack_NamesWhatTheRenamedFolderHoldsAlone(t *testing.T) {
	p := inRepoStoreProject(t)
	mustWrite(t, filepath.Join(p.code, ".wipnote/notes/Cargo.lock"), "a file with a runtime name\n")
	mustWrite(t, filepath.Join(p.code, ".wipnote/notes/same.md"), "same\n")
	var out bytes.Buffer
	mustMove(t, &out, false)
	store := filepath.Join(paths.ShadowRootFor(p.code), ".wipnote")
	mustWrite(t, filepath.Join(store, "features/feat-11111111.html"), "app side\n")
	mustWrite(t, filepath.Join(p.code, ".wipnote/styles.css"), "edited by hand\n")

	out.Reset()
	mustMove(t, &out, true)
	var differ, missing string
	for _, line := range strings.Split(out.String(), "\n") {
		if s, ok := strings.CutPrefix(line, "  Differ from the app store's copy: "); ok {
			differ = s
		}
		if s, ok := strings.CutPrefix(line, "  Not copied: "); ok {
			missing = s
		}
	}
	if !strings.Contains(differ, "feat-11111111.html") || !strings.Contains(differ, "styles.css") {
		t.Errorf("the output does not name both files that differ: %q", differ)
	}
	if !strings.Contains(missing, "notes/Cargo.lock") || !strings.Contains(missing, "writer.lease.pid") {
		t.Errorf("the output does not name both files that were not copied: %q", missing)
	}
	if strings.Contains(out.String(), "same.md") || strings.Contains(out.String(), "ou can delete it") {
		t.Errorf("the output names a copied file or says that the folder can go:\n%s", &out)
	}
	if got := mustRead(t, filepath.Join(movedFolder(t, p.code), "features/feat-11111111.html")); got != featureRecord("feat-11111111", " data-status=\"done\"") {
		t.Errorf("the renamed folder lost its version: %q", got)
	}
}

// One folder has many spellings on a file system that ignores case. The check
// compares the folders and not their names.
func TestStaysInside_ComparesFoldersNotSpelling(t *testing.T) {
	p := inRepoStoreProject(t)
	if _, err := os.Stat(filepath.Join(p.base, "DEV")); err != nil {
		t.Skip("the file system is case-sensitive")
	}
	inner := filepath.Join(p.code, "inner")
	mustWrite(t, filepath.Join(inner, "a.txt"), "x\n")
	link := filepath.Join(p.code, "link")
	if err := os.Symlink(filepath.Join(p.base, "DEV", "Code", "Inner"), link); err != nil {
		t.Fatal(err)
	}
	if err := staysInside(p.code, link); err != nil {
		t.Errorf("a link to a folder of the checkout is refused: %v", err)
	}

	var out bytes.Buffer
	mustMove(t, &out, false)
	root := paths.ShadowRootFor(p.code)
	t.Chdir(filepath.Join(filepath.Dir(paths.ProjectsDir()), "Projects", filepath.Base(root)))
	for _, untrack := range []bool{false, true} {
		if got := stoppedMove(t, untrack); !strings.Contains(got, "run it in the project") {
			t.Errorf("untrack %v: the error does not say where to run it:\n%s", untrack, got)
		}
	}
	mustRead(t, filepath.Join(root, ".wipnote/features/feat-11111111.html"))
}

// A named pipe has no content to compare, and opening one waits for a writer.
// The command names it as not copied.
func TestStoreMoveUntrack_DoesNotOpenANamedPipe(t *testing.T) {
	p := inRepoStoreProject(t)
	pipe := filepath.Join(p.code, ".wipnote/notes/pipe")
	mustWrite(t, filepath.Join(filepath.Dir(pipe), "a.md"), "x\n")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- runStoreMove(&out, false, true) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("store move --untrack: %v\n%s", err, &out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the command waits for the named pipe")
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "  Not copied: ") && strings.Contains(line, "notes/pipe") {
			return
		}
	}
	t.Errorf("the output does not name the pipe as not copied:\n%s", &out)
}
