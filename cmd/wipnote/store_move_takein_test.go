package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/paths"
)

// A second move takes in what the app store lacks: from the old folder, and
// from the folder that --untrack renamed. It appends the tail of a file that
// grew, names a file that differs and never overwrites one.
func TestStoreMove_SecondRunTakesInLateRecords(t *testing.T) {
	for _, untrack := range []bool{false, true} {
		p := inRepoStoreProject(t)
		log := "sessions/sess-1/events.ndjson"
		mustWrite(t, filepath.Join(p.code, ".wipnote", log), "one\n")
		var out bytes.Buffer
		mustMove(t, &out, untrack)
		old := filepath.Join(p.code, ".wipnote")
		if untrack {
			old = movedFolder(t, p.code)
		}
		store := filepath.Join(paths.ShadowRootFor(p.code), ".wipnote")
		mustWrite(t, filepath.Join(old, "features/feat-55555555.html"), "late\n")
		mustWrite(t, filepath.Join(old, log), "one\ntwo\n")
		mustWrite(t, filepath.Join(old, "features/feat-11111111.html"), "old side\n")
		mustWrite(t, filepath.Join(store, "features/feat-11111111.html"), "app side\n")
		mustWrite(t, filepath.Join(store, "features/feat-44444444.html"), "another command writes this\n")
		before := gitState(t, p.code)

		out.Reset()
		mustMove(t, &out, false)
		for rel, body := range map[string]string{
			"features/feat-55555555.html": "late\n",
			log:                           "one\ntwo\n",
			"features/feat-11111111.html": "app side\n",
		} {
			if got := mustRead(t, filepath.Join(store, rel)); got != body {
				t.Errorf("untrack %v: the app store's %s = %q, want %q", untrack, rel, got, body)
			}
		}
		for _, name := range []string{"feat-55555555.html", "feat-11111111.html", "differ"} {
			if !strings.Contains(out.String(), name) {
				t.Errorf("untrack %v: the output does not name %s:\n%s", untrack, name, &out)
			}
		}
		if got := mustRead(t, filepath.Join(old, "features/feat-11111111.html")); got != "old side\n" {
			t.Errorf("untrack %v: the old folder changed: %q", untrack, got)
		}
		if gitState(t, p.code) != before {
			t.Errorf("untrack %v: the second move changed the project", untrack)
		}
		if status := extGit(t, filepath.Dir(store), "status", "--porcelain", "--", ".wipnote/features/feat-55555555.html"); status != "" {
			t.Errorf("untrack %v: the late record is not committed in the app store: %s", untrack, status)
		}
		if status := extGit(t, filepath.Dir(store), "status", "--porcelain", "--", ".wipnote/features/feat-44444444.html"); !strings.HasPrefix(status, "??") {
			t.Errorf("untrack %v: the move committed a record that it did not copy: %q", untrack, status)
		}
	}
}

// copyOrCompare appends only when the app store's copy is a non-empty start of
// the old file.
func TestCopyOrCompare_AppendsOnlyToAPrefix(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, old, store, want string
		state                  storeFileState
	}{
		{"prefix", "a\nb\nc\n", "a\n", "a\nb\nc\n", storeFileGrown},
		{"same", "a\n", "a\n", "a\n", storeFileSame},
		{"other", "a\nb\n", "x\n", "x\n", storeFileDiffers},
		{"store is longer", "a\n", "a\nb\n", "a\nb\n", storeFileDiffers},
		{"empty store copy", "a\n", "", "", storeFileDiffers},
	}
	for _, c := range cases {
		from, to := filepath.Join(dir, c.name+"-old"), filepath.Join(dir, c.name+"-store")
		mustWrite(t, from, c.old)
		mustWrite(t, to, c.store)
		state, err := copyOrCompare(from, to)
		if err != nil || state != c.state {
			t.Errorf("%s: state %d, error %v, want state %d", c.name, state, err, c.state)
		}
		if got := mustRead(t, to); got != c.want {
			t.Errorf("%s: the app store's copy is %q, want %q", c.name, got, c.want)
		}
	}
}

// The store's own commit takes only the copied files. Another pending record and
// a change that is staged beside them stay as they are.
func TestCommitStoreFiles_LeavesOtherStagedFiles(t *testing.T) {
	p := newExternalProject(t)
	root := p.store(t)
	mustWrite(t, filepath.Join(root, "note.txt"), "mine\n")
	extGit(t, root, "add", "note.txt")
	mustWrite(t, filepath.Join(root, ".wipnote/features/feat-33333333.html"), "of another command\n")
	mustWrite(t, filepath.Join(root, ".wipnote/features/feat-22222222.html"), "x\n")
	mustWrite(t, filepath.Join(root, ".wipnote/sessions/s/events.ndjson"), "gitignored\n")
	copied := []string{"features/feat-22222222.html", "sessions/s/events.ndjson"}
	if err := commitStoreFiles(root, "add a record", copied); err != nil {
		t.Fatal(err)
	}
	if got := extGit(t, root, "show", "--name-only", "--format=%s", "HEAD"); got != "add a record\n\n.wipnote/features/feat-22222222.html" {
		t.Errorf("the commit holds:\n%s", got)
	}
	if got := extGit(t, root, "diff", "--cached", "--name-only"); got != "note.txt" {
		t.Errorf("staged after the commit: %q, want note.txt", got)
	}
	head := extGit(t, root, "rev-parse", "HEAD")
	if err := commitStoreFiles(root, "nothing new", copied); err != nil {
		t.Errorf("with nothing to commit: %v", err)
	}
	if extGit(t, root, "rev-parse", "HEAD") != head {
		t.Error("a run with no new store file made a commit")
	}
}

// queued lists the paths of the commits still queued for the checkout at top.
func queued(t *testing.T, top string) string {
	t.Helper()
	ob, err := openCommitOutbox(top)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := ob.Pending()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range pending {
		got = append(got, strings.Join(i.RelPaths, "+"))
	}
	return strings.Join(got, " ")
}

// A queued commit goes only when the app store holds the same content for each
// of its files. The others stay queued, and the output names their checkout.
func TestStoreMove_DropsOnlyQueuedCommitsItHolds(t *testing.T) {
	p := inRepoStoreProject(t) // queues feat-11111111 of the main checkout
	outboxes := t.TempDir()
	commitOutboxPath = func(root string) (string, error) {
		return filepath.Join(outboxes, filepath.Base(root)+".ndjson"), nil
	}
	enqueue := func(top string, rels ...string) {
		t.Helper()
		if err := appendCommitIntent(top, rels, "wipnote: edit", "", "update"); err != nil {
			t.Fatal(err)
		}
	}
	held, own := ".wipnote/features/feat-11111111.html", ".wipnote/features/feat-22222222.html"
	enqueue(p.code, held)
	enqueue(p.code, "docs/note.md")
	extGit(t, p.code, "stash", "-q")
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", "-b", "wt", wt)
	mustWrite(t, filepath.Join(wt, held), "the worktree's version\n")
	mustWrite(t, filepath.Join(wt, own), "only here\n")
	enqueue(wt, held)
	enqueue(wt, own)

	var out bytes.Buffer
	mustMove(t, &out, false)
	if got := queued(t, p.code); got != "docs/note.md" {
		t.Errorf("queued in the main checkout: %q, want only docs/note.md", got)
	}
	if got := queued(t, wt); got != held+" "+own {
		t.Errorf("queued in the worktree: %q, want both of its commits", got)
	}
	if !strings.Contains(out.String(), wt) || !strings.Contains(out.String(), own) {
		t.Errorf("the output does not name the commits that stay queued and their checkout:\n%s", &out)
	}
	// A run in the worktree takes the record in, so its commit can go.
	t.Chdir(wt)
	mustMove(t, &out, false)
	if got := queued(t, wt); got != held {
		t.Errorf("queued in the worktree after a run there: %q, want only %s", got, held)
	}
}

func mustAll(t *testing.T, s *delegationledger.Store) []delegationledger.Record {
	t.Helper()
	recs, err := s.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// A delegate run that started before the move records its end in the app
// store, and does not make the old folder again.
func TestDelegationLedger_RunThatEndsAfterTheMoveIsClosed(t *testing.T) {
	p := inRepoStoreProject(t)
	old := filepath.Join(p.code, ".wipnote")
	ledger := delegationledger.NewStore(old) // resolved before the move, as a running delegate command holds it
	row, err := ledger.Open(delegationledger.Record{Mode: delegationledger.ModeOneshot, Harness: "claude-print", Started: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	mustMove(t, &out, true)
	if len(mustAll(t, ledger)) == 0 {
		t.Error("a read through the old path finds no row after the move")
	}
	if err := ledger.Close(row.ID, delegationledger.CloseInfo{Reason: delegationledger.EndStop}); err != nil {
		t.Fatalf("close after the move: %v", err)
	}
	moved := delegationledger.NewStore(filepath.Join(paths.ShadowRootFor(p.code), ".wipnote"))
	if got, ok, err := moved.Get(row.ID); err != nil || !ok || got.IsOpen() {
		t.Errorf("the app store's ledger does not hold the closed row: ok=%v open=%v err=%v", ok, got.IsOpen(), err)
	}
	// A run that starts through the old path lands in the app store too.
	late, err := ledger.Open(delegationledger.Record{Mode: delegationledger.ModeOneshot, Harness: "claude-print"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := moved.Get(late.ID); !ok {
		t.Error("a run opened after the move is not in the app store's ledger")
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("a write through the old path made the old store folder again")
	}
}

// Only a real folder inside the checkout counts as a renamed store. A link
// with such a name can lead anywhere, so nothing behind it is copied.
func TestStoreMove_DoesNotReadALinkNamedLikeARenamedFolder(t *testing.T) {
	p := inRepoStoreProject(t)
	outside := filepath.Join(p.base, "outside")
	mustWrite(t, filepath.Join(outside, "features/feat-22222222.html"), "not of this project\n")
	link := filepath.Join(p.code, ".wipnote.moved-x")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for range 2 { // the first move and a later one
		mustMove(t, &out, false)
	}
	if _, err := os.Stat(filepath.Join(paths.ShadowRootFor(p.code), ".wipnote/features/feat-22222222.html")); err == nil {
		t.Error("a file from outside the checkout is in the app store")
	}
	if !strings.Contains(out.String(), "leave "+link+" alone") {
		t.Errorf("the output does not name the link it skips:\n%s", &out)
	}
}

// The same holds for a real folder that a linked parent takes out of the
// checkout.
func TestOldStoreFolders_StayInsideTheCheckout(t *testing.T) {
	p := inRepoStoreProject(t)
	sub, outside := filepath.Join(p.code, "sub"), filepath.Join(p.base, "outside")
	mustWrite(t, filepath.Join(sub, ".wipnote/features/feat-22222222.html"), "x\n")
	extGit(t, p.code, "rm", "-r", "-q", "-f", ".wipnote")
	if err := os.RemoveAll(filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	var out bytes.Buffer
	mustMove(t, &out, true)
	mustWrite(t, filepath.Join(outside, ".wipnote.moved-20260102T030405.000000000Z/features/feat-33333333.html"), "x\n")
	t.Chdir(p.code)
	if err := os.Rename(sub, filepath.Join(p.base, "kept")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, sub); err != nil {
		t.Fatal(err)
	}
	mustMove(t, &out, false)
	if _, err := os.Stat(filepath.Join(paths.ShadowRootFor(p.code), ".wipnote/features/feat-33333333.html")); err == nil {
		t.Error("a file from outside the checkout is in the app store")
	}
}

// A queued commit stays while a renamed folder holds another version of its
// file, also when the folder that was read first matches the app store.
func TestStoreMove_KeepsAQueuedCommitARenamedFolderDiffersFrom(t *testing.T) {
	p := inRepoStoreProject(t) // queues feat-11111111
	rel := "features/feat-11111111.html"
	older := filepath.Join(p.code, ".wipnote.moved-20260102T030405.000000000Z", rel)
	mustWrite(t, older, "another version\n")
	var out bytes.Buffer
	mustMove(t, &out, false)
	if got := queued(t, p.code); got != ".wipnote/"+rel {
		t.Errorf("queued: %q, want the commit of %s", got, rel)
	}
	// With the same version in every folder the commit can go.
	mustWrite(t, older, featureRecord("feat-11111111", " data-status=\"done\""))
	mustMove(t, &out, false)
	if got := queued(t, p.code); got != "" {
		t.Errorf("queued: %q, want nothing", got)
	}
}

// A later move does not follow a .wipnote that a link outside the checkout has
// replaced, and names it.
func TestStoreMove_LaterRunSkipsAStoreFolderThatLeadsOutside(t *testing.T) {
	p := inRepoStoreProject(t)
	var out bytes.Buffer
	mustMove(t, &out, false)
	outside, old := filepath.Join(p.base, "outside"), filepath.Join(p.code, ".wipnote")
	mustWrite(t, filepath.Join(outside, "features/feat-22222222.html"), "not of this project\n")
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, old); err != nil {
		t.Fatal(err)
	}
	mustMove(t, &out, false)
	if _, err := os.Stat(filepath.Join(paths.ShadowRootFor(p.code), ".wipnote/features/feat-22222222.html")); err == nil {
		t.Error("a file from outside the checkout is in the app store")
	}
	if !strings.Contains(out.String(), "leave "+old+" alone") {
		t.Errorf("the output does not name the link it skips:\n%s", &out)
	}
}

// pointGitAt sets the variables that git sets for a hook of the repo at dir.
func pointGitAt(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_WORK_TREE", dir)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(dir, ".git", "index"))
}

// unpointGit removes them again, so that the checks of a test see each repo.
func unpointGit() {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		os.Unsetenv(name)
	}
}

// Run from a git hook, a store command still commits to the app store and
// leaves the project's repo alone.
func TestStoreCommands_IgnoreTheGitVariablesOfAHook(t *testing.T) {
	p := inRepoStoreProject(t)
	home := filepath.Join(p.base, "home")
	fakeOldHomeStore(t, filepath.Join(home, ".wipnote"))
	before := gitState(t, p.code)
	committed := func(root, rel string) {
		t.Helper()
		if now := gitState(t, p.code); now != before {
			t.Errorf("the command changed the project:\n%s\nwas:\n%s", now, before)
		}
		if got := extGit(t, root, "ls-tree", "-r", "--name-only", "HEAD", "--", rel); got != rel {
			t.Errorf("%s does not hold %s in its last commit", root, rel)
		}
	}
	var out bytes.Buffer
	pointGitAt(t, p.code)
	mustMove(t, &out, false)
	unpointGit()
	mustWrite(t, filepath.Join(p.code, ".wipnote/features/feat-22222222.html"), "late\n")
	before = gitState(t, p.code)
	pointGitAt(t, p.code)
	mustMove(t, &out, false)
	unpointGit()
	committed(paths.ShadowRootFor(p.code), ".wipnote/features/feat-22222222.html")

	pointGitAt(t, p.code)
	if err := runStoreImportHome(&out, false); err != nil {
		t.Fatal(err)
	}
	unpointGit()
	committed(paths.ShadowRootFor(home), ".wipnote/features/feat-11111111.html")
}

// The queue step skips the same store folder as the copy step. What lies behind
// a link out of the checkout says nothing about a queued commit, so it stays.
func TestStoreMove_QueueStepSkipsAStoreFolderThatLeadsOutside(t *testing.T) {
	p := inRepoStoreProject(t)
	var out bytes.Buffer
	mustMove(t, &out, false)
	rel := "features/feat-11111111.html"
	if err := appendCommitIntent(p.code, []string{".wipnote/" + rel}, "wipnote: edit", "", "update"); err != nil {
		t.Fatal(err)
	}
	outside, old := filepath.Join(p.base, "outside"), filepath.Join(p.code, ".wipnote")
	if err := os.Rename(old, outside); err != nil { // the same content as the app store
		t.Fatal(err)
	}
	if err := os.Symlink(outside, old); err != nil {
		t.Fatal(err)
	}
	mustMove(t, &out, false)
	if got := queued(t, p.code); got != ".wipnote/"+rel {
		t.Errorf("queued: %q, want the commit of %s", got, rel)
	}
}

// A folder that a run skips can hold a file the app store lacks, so its absence
// from the folders that were read does not show that the file is gone.
func TestStoreMove_KeepsAQueuedCommitOfAFileOnlyASkippedFolderHolds(t *testing.T) {
	p := inRepoStoreProject(t)
	var out bytes.Buffer
	mustMove(t, &out, false)
	rel := "features/feat-22222222.html"
	outside, old := filepath.Join(p.base, "outside"), filepath.Join(p.code, ".wipnote")
	if err := os.Rename(old, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, rel), []byte("late record"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, old); err != nil {
		t.Fatal(err)
	}
	if err := appendCommitIntent(p.code, []string{".wipnote/" + rel}, "wipnote: edit", "", "update"); err != nil {
		t.Fatal(err)
	}
	mustMove(t, &out, false)
	if got := queued(t, p.code); got != ".wipnote/"+rel {
		t.Errorf("queued: %q, want the commit of %s", got, rel)
	}
}

// A folder that cannot be read may hold records, so it is skipped by name and
// does not pass for a folder that is not there.
func TestOldStoreFolders_NamesWhatItCannotRead(t *testing.T) {
	top := t.TempDir()
	old := filepath.Join(top, ".wipnote")
	if err := os.Symlink(filepath.Join(top, "unmounted"), old); err != nil {
		t.Fatal(err)
	}
	if folders, skipped := oldStoreFolders(top, ".wipnote", ""); len(folders) != 0 || !slices.Equal(skipped, []string{old}) {
		t.Errorf("a link to a missing folder: folders %q, skipped %q", folders, skipped)
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	closed := filepath.Join(top, "sub")
	if err := os.Mkdir(closed, 0o300); err != nil { // its files are reachable, its list is not
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	if _, skipped := oldStoreFolders(top, "sub/.wipnote", ""); !slices.Equal(skipped, []string{closed}) {
		t.Errorf("an unreadable parent: skipped %q", skipped)
	}
}

// Without content to compare, a missing file can be a deleted one or one in a
// folder out of reach, so its queued commit stays.
func TestStoreMove_KeepsAQueuedCommitOfAFileFoundNowhere(t *testing.T) {
	p := inRepoStoreProject(t)
	rel := ".wipnote/features/feat-33333333.html"
	if err := appendCommitIntent(p.code, []string{rel}, "wipnote: delete", "", "delete"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	mustMove(t, &out, false)
	if got := queued(t, p.code); got != rel {
		t.Errorf("queued: %q, want %s", got, rel)
	}
	if !strings.Contains(out.String(), "still queued in") {
		t.Errorf("the output does not name the queued commit:\n%s", out.String())
	}
}

func TestHoldsVersion_IsFalseWhenBothFilesAreMissing(t *testing.T) {
	old, store := t.TempDir(), t.TempDir()
	if err := os.Symlink(filepath.Join(old, "gone"), filepath.Join(old, "a.html")); err != nil {
		t.Fatal(err)
	}
	if holdsVersion([]string{old}, "a.html", store) {
		t.Error("a link to a missing file counts as the store's version")
	}
}
