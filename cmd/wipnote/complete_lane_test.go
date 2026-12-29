package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// startedLane makes a temp project with one started feature and returns the
// repo root, the store, the item id and its lane worktree.
func startedLane(t *testing.T) (root, hgDir, feat, wt string) {
	t.Helper()
	root, hgDir = prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat = createItem(t, hgDir, "feature", "Done Lane", trackID)
	startForLaneTest(t, "feature", feat)
	wt = filepath.Join(root, ".claude", "worktrees", "lanes", trackID, feat)
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("no lane worktree: %v", err)
	}
	return root, hgDir, feat, wt
}

// completeFeature completes feat and asks for its lane to be removed.
func completeFeature(t *testing.T, feat string) string {
	t.Helper()
	return completeWith(t, feat, "--remove-lane")
}

// completeWith runs the complete command with the given flags.
func completeWith(t *testing.T, feat string, flags ...string) string {
	t.Helper()
	cmd := wiCompleteCmd("feature") // sets every flag variable to its default
	t.Cleanup(func() { wiCompleteCmd("feature"); wiRemoveLane.set = false })
	cmd.SetArgs(append([]string{feat, "--accepted-advisory", "unit test", "--allow-dirty"}, flags...))
	var err error
	out := captureStdout(t, func() { err = cmd.Execute() })
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	return out
}

func hasRef(root, branch string) bool {
	return exec.Command("git", "-C", root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

func wantKeptLane(t *testing.T, root, feat, wt, out, why string) {
	t.Helper()
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("worktree removed: %v\n%s", err, out)
	}
	if !hasRef(root, "feature/"+feat) {
		t.Errorf("branch deleted\n%s", out)
	}
	if !strings.Contains(out, "Lane worktree kept: .claude/worktrees/lanes/") || !strings.Contains(out, why) {
		t.Errorf("output lacks the reason %q:\n%s", why, out)
	}
}

func commitInLane(t *testing.T, wt string) string {
	t.Helper()
	writeGuardFile(t, filepath.Join(wt, "work.txt"), "work\n")
	provGit(t, wt, "add", "work.txt")
	provGit(t, wt, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "-m", "work")
	return provGit(t, wt, "rev-parse", "HEAD")
}

func TestCompleteRemovesCleanLaneAndEmptyBranch(t *testing.T) {
	root, _, feat, wt := startedLane(t)
	out := completeFeature(t, feat)
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree stays: %v\n%s", err, out)
	}
	if hasRef(root, "feature/"+feat) {
		t.Errorf("branch stays\n%s", out)
	}
	saved := provGit(t, root, "for-each-ref", "--format=%(refname)", "refs/wipnote-archive/feature/"+feat+"/")
	if !strings.Contains(out, "Lane worktree removed") || saved == "" || !strings.Contains(out, "tip saved at "+saved) {
		t.Errorf("saved ref %q, output:\n%s", saved, out)
	}
}

// ignoreInRepo sets the repository's own ignore rules, for every worktree.
func ignoreInRepo(t *testing.T, root, rules string) {
	t.Helper()
	writeGuardFile(t, filepath.Join(root, ".git", "info", "exclude"), ".wipnote/\n"+rules)
}

// trackPackageJSON commits the file that lets a tool make node_modules again.
func trackPackageJSON(t *testing.T, wt string) {
	t.Helper()
	writeGuardFile(t, filepath.Join(wt, "package.json"), "{}\n")
	provGit(t, wt, "add", "package.json")
	provGit(t, wt, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "-m", "package")
}

// Git status does not show an ignored file, so only the lane holds it.
func TestCompleteKeepsLaneWithIgnoredFiles(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	ignoreInRepo(t, root, "notes.log\nnode_modules/\n")
	trackPackageJSON(t, wt)
	writeGuardFile(t, filepath.Join(wt, "notes.log"), "keep me\n")
	writeGuardFile(t, filepath.Join(wt, "node_modules", "p", "index.js"), "x\n")
	out := completeFeature(t, feat)
	wantKeptLane(t, root, feat, wt, out, "notes.log")
	if strings.Contains(out, "node_modules") {
		t.Errorf("output blames build output:\n%s", out)
	}
	if got, err := os.ReadFile(filepath.Join(wt, "notes.log")); err != nil || string(got) != "keep me\n" {
		t.Errorf("ignored file = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(hgDir, "archive", "worktrees")); !os.IsNotExist(err) {
		t.Errorf("a kept lane was archived: %v", err)
	}
}

func TestCompleteRemovesLaneWithOnlyBuildOutput(t *testing.T) {
	root, _, feat, wt := startedLane(t)
	ignoreInRepo(t, root, "node_modules/\n__pycache__/\n")
	trackPackageJSON(t, wt)
	for _, f := range []string{"node_modules/p/index.js", "sub/__pycache__/a.pyc"} {
		writeGuardFile(t, filepath.Join(wt, filepath.FromSlash(f)), "x\n")
	}
	out := completeFeature(t, feat)
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree stays: %v\n%s", err, out)
	}
}

func TestCompleteKeepsLaneWithHiddenEdit(t *testing.T) {
	root, _, feat, wt := startedLane(t)
	commitInLane(t, wt)
	provGit(t, wt, "update-index", "--assume-unchanged", "work.txt")
	writeGuardFile(t, filepath.Join(wt, "work.txt"), "a longer hidden edit\n")
	if out := provGit(t, wt, "status", "--porcelain"); out != "" {
		t.Skipf("git shows the edit itself: %s", out)
	}
	wantKeptLane(t, root, feat, wt, completeFeature(t, feat), "hidden")
	if got, err := os.ReadFile(filepath.Join(wt, "work.txt")); err != nil || string(got) != "a longer hidden edit\n" {
		t.Errorf("edit = %q, %v", got, err)
	}
}

func TestCompleteKeepsUnmergedBranchAndNamesTip(t *testing.T) {
	root, _, feat, wt := startedLane(t)
	tip := commitInLane(t, wt)
	out := completeFeature(t, feat)
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree stays: %v\n%s", err, out)
	}
	if !hasRef(root, "feature/"+feat) || !strings.Contains(out, tip[:12]) {
		t.Errorf("branch must stay with tip %s:\n%s", tip[:12], out)
	}
}

func TestCompleteKeepsLaneInUse(t *testing.T) {
	for name, tc := range map[string]struct {
		why string
		use func(t *testing.T, root, wt string)
	}{
		"dirty":   {"untracked", func(t *testing.T, _, wt string) { writeGuardFile(t, filepath.Join(wt, "new.txt"), "x\n") }},
		"locked":  {"locked", func(t *testing.T, root, wt string) { provGit(t, root, "worktree", "lock", wt) }},
		"current": {"current", func(t *testing.T, _, wt string) { t.Chdir(wt) }},
		"worker":  {"busy", func(t *testing.T, root, wt string) { openWorker(t, root, "busy", wt) }},
	} {
		t.Run(name, func(t *testing.T) {
			root, _, feat, wt := startedLane(t)
			tc.use(t, root, wt)
			wantKeptLane(t, root, feat, wt, completeFeature(t, feat), tc.why)
		})
	}
}

func TestCompleteKeepsLaneAnotherUnfinishedItemUses(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	const other = "feat-0000beef"
	guardItem(t, hgDir, other, "in-progress")
	shareLane(t, hgDir, feat, other)
	out := completeFeature(t, feat)
	wantKeptLane(t, root, feat, wt, out, other)
}

// An item can work on a branch without a lane of its own.
func TestCompleteKeepsLaneOfABranchRecordedForAnotherItem(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	const other = "feat-0000beef"
	guardItem(t, hgDir, other, "in-progress")
	writeGuardFile(t, filepath.Join(hgDir, gitlink.FileName), `[{"name":"feature/`+feat+`","item_id":"`+other+`"}]`)
	out := completeFeature(t, feat)
	wantKeptLane(t, root, feat, wt, out, other)
}

func TestCompleteSucceedsWhenRemovalFails(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	store, err := runstore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	// A folder where the lock file goes: the strict lock cannot be taken.
	if err := os.MkdirAll(filepath.Join(store.Root(), "worktrees.lock"+".lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	if release, err := filelock.GuardStrict(filepath.Join(store.Root(), "worktrees.lock")); err == nil {
		release()
		t.Fatal("setup did not block the lock")
	}
	out := completeFeature(t, feat)
	wantKeptLane(t, root, feat, wt, out, "lock")
	if data, err := os.ReadFile(filepath.Join(hgDir, "features", feat+".html")); err != nil || !strings.Contains(string(data), `data-status="done"`) {
		t.Errorf("item not done: %v", err)
	}
}

// The lane record can outlive the repository, and then the lane still has a path.
func TestRemoveItemLaneSaysWhyWithoutARepository(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "moved.git")); err != nil {
		t.Fatal(err)
	}
	out := removeItemLane(hgDir, feat)
	if !strings.Contains(out, "Lane worktree kept: .claude/worktrees/lanes/") || !strings.Contains(out, "repository") {
		t.Errorf("output = %q", out)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Error(err)
	}
}

func TestCompleteFiresNoCompletionOfAnotherItem(t *testing.T) {
	_, hgDir, feat, wt := startedLane(t)
	trackID := filepath.Base(filepath.Dir(wt))
	// createItem returns the last id by name, not the newest, so find the
	// new one among the files.
	createItem(t, hgDir, "feature", "Other", trackID)
	files, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	other := ""
	for _, f := range files {
		if id := strings.TrimSuffix(filepath.Base(f), ".html"); id != feat {
			other = id
		}
	}
	if other == "" {
		t.Fatal("no second item")
	}
	startForLaneTest(t, "feature", other)
	completeFeature(t, feat)
	data, err := os.ReadFile(filepath.Join(hgDir, "features", other+".html"))
	if err != nil || !strings.Contains(string(data), `data-status="in-progress"`) {
		t.Errorf("other item changed: %v", err)
	}
}

// shareLane records other on the same lane worktree as feat.
func shareLane(t *testing.T, hgDir, feat, other string) {
	t.Helper()
	store := lane.NewStore(hgDir)
	l, err := store.FindByItem(feat)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(l.TrackID, func(l *models.Lane) error {
		e := *l.Item(feat)
		e.ItemID, e.Branch = other, "feature/"+other
		l.Items = append(l.Items, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A restart can land between "done" and the lane lock, so removal must read
// the status again.
func TestRemoveItemLaneKeepsLaneOfRestartedItem(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	wantKeptLane(t, root, feat, wt, removeItemLane(hgDir, feat), "in-progress")
}

func TestStartAfterRemovalRecreatesBranchAtDeletedTip(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	tip := commitInLane(t, wt)
	bare := t.TempDir()
	provGit(t, bare, "init", "-q", "--bare")
	provGit(t, root, "remote", "add", "origin", bare)
	provGit(t, wt, "push", "-q", "-u", "origin", "HEAD")
	out := completeFeature(t, feat)
	if hasRef(root, "feature/"+feat) {
		t.Fatalf("pushed branch stays, so nothing to recreate:\n%s", out)
	}
	startForLaneTest(t, "feature", feat)
	if got := provGit(t, wt, "rev-parse", "HEAD"); got != tip {
		t.Errorf("branch recreated at %s, want the pushed commit %s", got, tip)
	}
	provGit(t, wt, "pull", "-q", "--ff-only") // needs the upstream back
	l, err := lane.NewStore(hgDir).FindByItem(feat)
	if err != nil || l.Item(feat).DeletedTip+l.Item(feat).DeletedUpstream != "" {
		t.Errorf("deleted tip stays recorded after the branch is back: %v", err)
	}
}

// The lane record can be read but not written: another entry breaks a rule
// that only a write checks. File modes would not stop root.
func TestCompleteKeepsBranchWhenTipCannotBeRecorded(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	shareLane(t, hgDir, feat, "feat-0000beef")
	setLaneWorktree(t, hgDir, "feat-0000beef", "elsewhere")
	l, err := lane.NewStore(hgDir).FindByItem(feat)
	if err != nil {
		t.Fatal(err)
	}
	record := lane.NewStore(hgDir).Path(l.TrackID)
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.ReplaceAll(string(data), `data-worktree="elsewhere"`, `data-worktree="/elsewhere"`)
	if broken == string(data) {
		t.Fatal("setup did not change the record")
	}
	writeGuardFile(t, record, broken)
	out := completeFeature(t, feat)
	if !hasRef(root, "feature/"+feat) || !strings.Contains(out, "could not be noted") {
		t.Errorf("branch must stay when its tip cannot be recorded (%s):\n%s", wt, out)
	}
}

// setLaneWorktree points itemID's lane entry at the folder rel.
func setLaneWorktree(t *testing.T, hgDir, itemID, rel string) {
	t.Helper()
	store := lane.NewStore(hgDir)
	l, err := store.FindByItem(itemID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(l.TrackID, func(l *models.Lane) error {
		l.Item(itemID).Worktree = rel
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Where names ignore case, one folder has many spellings.
func TestCompleteKeepsLaneAnotherItemSpellsDifferently(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	const other = "feat-0000beef"
	guardItem(t, hgDir, other, "in-progress")
	shareLane(t, hgDir, feat, other)
	rel, err := filepath.Rel(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	rel = filepath.ToSlash(filepath.Join(filepath.Dir(rel), strings.ToUpper(filepath.Base(rel))))
	if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
		t.Skip("this file system tells the spellings apart")
	}
	setLaneWorktree(t, hgDir, other, rel)
	wantKeptLane(t, root, feat, wt, completeFeature(t, feat), other)
}

func TestCompleteKeepsLaneThatLinksOutsideTheLanesFolder(t *testing.T) {
	root, _, feat, wt := startedLane(t)
	outside := filepath.Join(t.TempDir(), "checkout")
	provGit(t, root, "worktree", "move", wt, outside)
	if err := os.Symlink(outside, wt); err != nil {
		t.Fatal(err)
	}
	out := completeFeature(t, feat)
	wantKeptLane(t, root, feat, outside, out, "symbolic link")
}

func TestCompleteKeepsLaneAnotherItemReachesByLink(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	const other = "feat-0000beef"
	guardItem(t, hgDir, other, "in-progress")
	shareLane(t, hgDir, feat, other)
	alias := filepath.Join(filepath.Dir(wt), other)
	if err := os.Symlink(wt, alias); err != nil {
		t.Fatal(err)
	}
	setLaneWorktree(t, hgDir, other, lane.WorktreeRel(filepath.Base(filepath.Dir(wt)), other))
	wantKeptLane(t, root, feat, wt, completeFeature(t, feat), other)
}

// The tip is recorded before the delete, so a delete that fails must clear it:
// the branch can move on afterwards.
func TestCompleteClearsDeletedTipWhenBranchStays(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	branch := "feature/" + feat
	lock := filepath.Join(root, ".git", "refs", "heads", "feature", feat+".lock")
	writeGuardFile(t, lock, "")
	out := completeFeature(t, feat)
	if !hasRef(root, branch) || !strings.Contains(out, "would not delete it") {
		t.Fatalf("setup did not make the delete fail:\n%s", out)
	}
	store := lane.NewStore(hgDir)
	deletedTip := func() string {
		l, err := store.FindByItem(feat)
		if err != nil {
			t.Fatal(err)
		}
		return l.Item(feat).DeletedTip
	}
	if got := deletedTip(); got != "" {
		t.Errorf("tip %s stays recorded while the branch exists", got)
	}

	// A start with a stale field and an existing branch leaves the branch be.
	old := provGit(t, root, "rev-parse", branch)
	moved := provGit(t, root, "-c", "user.email=t@example.com", "-c", "user.name=t",
		"commit-tree", "-p", old, "-m", "moved", old+"^{tree}")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	provGit(t, root, "update-ref", "refs/heads/"+branch, moved)
	l, err := store.FindByItem(feat)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(l.TrackID, func(l *models.Lane) error {
		l.Item(feat).DeletedTip = old
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	startForLaneTest(t, "feature", feat)
	if got := provGit(t, wt, "rev-parse", "HEAD"); got != moved {
		t.Errorf("lane at %s, want the moved branch %s", got, moved)
	}
	if got := deletedTip(); got != "" {
		t.Errorf("start left tip %s recorded", got)
	}
}

// The other item was done when the completion looked, and starts again while
// the lane is being removed.
func TestCompleteKeepsLaneAnotherItemRestartsMeanwhile(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	const other = "feat-0000beef"
	guardItem(t, hgDir, other, "done")
	shareLane(t, hgDir, feat, other)
	beforeLaneRecheck = func() { guardItem(t, hgDir, other, "in-progress") }
	t.Cleanup(func() { beforeLaneRecheck = func() {} })
	wantKeptLane(t, root, feat, wt, completeFeature(t, feat), other)
}

func TestCompleteKeepsLaneWhoseLinkStaysInside(t *testing.T) {
	root, _, feat, wt := startedLane(t)
	moved := wt + "-moved"
	provGit(t, root, "worktree", "move", wt, moved)
	if err := os.Symlink(moved, wt); err != nil {
		t.Fatal(err)
	}
	wantKeptLane(t, root, feat, moved, completeFeature(t, feat), "symbolic link")
}

func TestCompleteKeepsLaneAnotherItemIsLinkedToMeanwhile(t *testing.T) {
	root, hgDir, feat, wt := startedLane(t)
	const other = "feat-0000beef"
	guardItem(t, hgDir, other, "in-progress")
	beforeLaneRecheck = func() {
		writeGuardFile(t, filepath.Join(hgDir, gitlink.FileName), `[{"name":"feature/`+feat+`","item_id":"`+other+`"}]`)
	}
	t.Cleanup(func() { beforeLaneRecheck = func() {} })
	wantKeptLane(t, root, feat, wt, completeFeature(t, feat), other)
}
