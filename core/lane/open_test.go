package lane_test

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/worktree"
)

func TestMain(m *testing.M) {
	// Lane open must never fork `wipnote reindex` from a test binary.
	worktree.SetReindexFnForTest(func(string, io.Writer) {})
	os.Exit(m.Run())
}

// git runs a git command in dir and returns trimmed stdout, failing the test
// on error.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

// newRepo makes a repo on branch main with one commit and no remote.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commitFile(t, dir, "README.md", "seed")
	return dir
}

// newClone makes an upstream repo and a clone of it, so the clone has
// origin/HEAD pointing at origin/main. It returns the clone.
func newClone(t *testing.T) string {
	t.Helper()
	upstream := newRepo(t)
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, filepath.Dir(clone), "clone", "-q", upstream, clone)
	return clone
}

func commitFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "--", name)
	git(t, dir, "commit", "-q", "-m", "add "+name)
	return git(t, dir, "rev-parse", "HEAD")
}

// moveHeadAway checks out a new branch in dir with one more commit, so HEAD
// no longer equals the default branch.
func moveHeadAway(t *testing.T, dir, branch string) string {
	t.Helper()
	git(t, dir, "checkout", "-q", "-b", branch)
	return commitFile(t, dir, branch+".txt", branch)
}

func openReq(repo, store, laneID, itemID, kind string) lane.OpenRequest {
	return lane.OpenRequest{
		RepoRoot:   repo,
		WipnoteDir: store,
		LaneID:     laneID,
		ItemID:     itemID,
		Kind:       kind,
	}
}

func open(t *testing.T, req lane.OpenRequest) *lane.OpenResult {
	t.Helper()
	res, err := lane.Open(req, io.Discard)
	if err != nil {
		t.Fatalf("lane open %s: %v", req.ItemID, err)
	}
	return res
}

func tipOf(t *testing.T, repo, branch string) string {
	t.Helper()
	return git(t, repo, "rev-parse", "refs/heads/"+branch)
}

func TestLaneOpen_OneLanePerTrack(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")

	open(t, openReq(repo, store, "trk-11111111", "feat-aaaaaaaa", "feature"))
	open(t, openReq(repo, store, "trk-11111111", "bug-bbbbbbbb", "bug"))

	lanes, err := lane.NewStore(store).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(lanes) != 1 {
		t.Fatalf("want 1 lane for one track, got %d", len(lanes))
	}
	l := lanes[0]
	if l.TrackID != "trk-11111111" || l.State != models.LaneOpen {
		t.Errorf("lane = %s/%s, want trk-11111111/open", l.TrackID, l.State)
	}
	if len(l.Items) != 2 {
		t.Fatalf("want 2 item entries, got %d", len(l.Items))
	}
	files, _ := filepath.Glob(filepath.Join(store, "lanes", "*.html"))
	if len(files) != 1 || filepath.Base(files[0]) != "trk-11111111.html" {
		t.Errorf("want one record lanes/trk-11111111.html, got %v", files)
	}
}

func TestLaneOpen_ReentersExistingLane(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	req := openReq(repo, store, "trk-22222222", "feat-cccccccc", "feature")

	first := open(t, req)
	second := open(t, req)

	if !first.Created || second.Created {
		t.Errorf("created flags = %v then %v, want true then false", first.Created, second.Created)
	}
	if first.Item.Branch != second.Item.Branch || first.Item.Worktree != second.Item.Worktree {
		t.Errorf("re-entry changed the entry: %+v vs %+v", first.Item, second.Item)
	}
	l, err := lane.NewStore(store).Read("trk-22222222")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 1 {
		t.Errorf("re-entry must not add an entry, got %d", len(l.Items))
	}
}

func TestLaneOpen_EveryItemGetsOwnBranchFromDefault(t *testing.T) {
	repo := newClone(t)
	defaultSHA := git(t, repo, "rev-parse", "origin/main")
	headSHA := moveHeadAway(t, repo, "local-work")
	store := filepath.Join(t.TempDir(), ".wipnote")

	res := open(t, openReq(repo, store, "trk-33333333", "feat-dddddddd", "feature"))

	if res.Item.Branch != "feature/feat-dddddddd" {
		t.Errorf("branch = %q, want feature/feat-dddddddd", res.Item.Branch)
	}
	if res.Item.BaseRef != "origin/main" {
		t.Errorf("base ref = %q, want origin/main", res.Item.BaseRef)
	}
	if res.Item.BaseSHA != defaultSHA {
		t.Errorf("base sha = %q, want origin/main %q", res.Item.BaseSHA, defaultSHA)
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != defaultSHA || tip == headSHA {
		t.Errorf("branch tip = %q, want origin/main %q and not HEAD %q", tip, defaultSHA, headSHA)
	}
	wt := filepath.Join(repo, filepath.FromSlash(res.Item.Worktree))
	if got := git(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != res.Item.Branch {
		t.Errorf("worktree is on %q, want %q", got, res.Item.Branch)
	}

	bug := open(t, openReq(repo, store, "trk-33333333", "bug-eeeeeeee", "bug"))
	if bug.Item.Branch != "bug/bug-eeeeeeee" {
		t.Errorf("bug branch = %q, want bug/bug-eeeeeeee", bug.Item.Branch)
	}
	if bug.Item.Worktree == res.Item.Worktree {
		t.Errorf("two items share worktree %q", bug.Item.Worktree)
	}
}

func TestLaneOpen_FirstItemDoesNotReuseTrackBranch(t *testing.T) {
	repo := newRepo(t)
	defaultSHA := git(t, repo, "rev-parse", "main")
	// A legacy track branch holding an earlier item's commit.
	trackTip := moveHeadAway(t, repo, "trk-44444444")
	git(t, repo, "checkout", "-q", "main")
	store := filepath.Join(t.TempDir(), ".wipnote")

	res := open(t, openReq(repo, store, "trk-44444444", "feat-ffffffff", "feature"))

	if res.Item.Branch == "trk-44444444" {
		t.Fatalf("first item reused the track branch")
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != defaultSHA || tip == trackTip {
		t.Errorf("first item tip = %q, want default %q, not track tip %q", tip, defaultSHA, trackTip)
	}
}

func TestLaneOpen_SecondItemNotCutFromFirst(t *testing.T) {
	repo := newRepo(t)
	defaultSHA := git(t, repo, "rev-parse", "main")
	store := filepath.Join(t.TempDir(), ".wipnote")

	first := open(t, openReq(repo, store, "trk-55555555", "feat-11112222", "feature"))
	firstWT := filepath.Join(repo, filepath.FromSlash(first.Item.Worktree))
	firstTip := commitFile(t, firstWT, "first.txt", "first item work")

	// Start the second item from inside the first item's worktree: its HEAD is
	// the first item's branch, which must not be the cut point.
	req := openReq(firstWT, store, "trk-55555555", "feat-33334444", "feature")
	req.RepoRoot = repo
	second := open(t, req)

	if tip := tipOf(t, repo, second.Item.Branch); tip != defaultSHA || tip == firstTip {
		t.Errorf("second item tip = %q, want default %q, not first item tip %q", tip, defaultSHA, firstTip)
	}
	if second.Item.BaseSHA != defaultSHA {
		t.Errorf("second item base = %q, want %q", second.Item.BaseSHA, defaultSHA)
	}
}

func TestLaneOpen_RollbackOnWorktreeFailure(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	// A plain file where the lanes folder must go makes worktree creation fail.
	if err := os.MkdirAll(filepath.Join(repo, ".claude", "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".claude", "worktrees", "lanes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := lane.Open(openReq(repo, store, "trk-66666666", "feat-55556666", "feature"), io.Discard)
	if err == nil {
		t.Fatal("want an error when the worktree cannot be created")
	}
	if _, statErr := os.Stat(filepath.Join(store, "lanes", "trk-66666666.html")); !os.IsNotExist(statErr) {
		t.Errorf("a failed worktree creation wrote a lane record (stat err %v)", statErr)
	}
	branches := git(t, repo, "branch", "--list", "feature/feat-55556666")
	if branches != "" {
		t.Errorf("a failed worktree creation left branch %q", branches)
	}
}

func TestLaneOpen_RollbackUndoesNewEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	res := open(t, openReq(repo, store, "trk-77777777", "feat-77778888", "feature"))

	if err := res.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(res.Item.Worktree))); !os.IsNotExist(err) {
		t.Errorf("rollback left the worktree (stat err %v)", err)
	}
	if got := git(t, repo, "branch", "--list", res.Item.Branch); got != "" {
		t.Errorf("rollback left branch %q", got)
	}
	if _, err := os.Stat(filepath.Join(store, "lanes", "trk-77777777.html")); !os.IsNotExist(err) {
		t.Errorf("rollback left the lane record (stat err %v)", err)
	}
}

func TestLaneOpen_NoRemoteUsesLocalDefault(t *testing.T) {
	repo := newRepo(t)
	defaultSHA := git(t, repo, "rev-parse", "main")
	headSHA := moveHeadAway(t, repo, "side")
	store := filepath.Join(t.TempDir(), ".wipnote")

	res := open(t, openReq(repo, store, "trk-88888888", "feat-99990000", "feature"))

	if res.Item.BaseRef != "main" {
		t.Errorf("base ref = %q, want local main", res.Item.BaseRef)
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != defaultSHA || tip == headSHA {
		t.Errorf("tip = %q, want main %q and not HEAD %q", tip, defaultSHA, headSHA)
	}
}

func TestLaneOpen_PrintsBranchAndWorktree(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	var out bytes.Buffer
	if _, err := lane.Open(openReq(repo, store, "trk-99999999", "feat-abcdef01", "feature"), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"feature/feat-abcdef01", ".claude/worktrees/lanes/trk-99999999/feat-abcdef01"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("open output %q lacks %q", out.String(), want)
		}
	}
}

func TestLaneOpen_SecondItemReentersLane(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	var first, second bytes.Buffer
	if _, err := lane.Open(openReq(repo, store, "trk-0f0f0f0f", "feat-0f0f0f01", "feature"), &first); err != nil {
		t.Fatal(err)
	}
	if _, err := lane.Open(openReq(repo, store, "trk-0f0f0f0f", "bug-0f0f0f02", "bug"), &second); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.String(), "(opened)") {
		t.Errorf("first item output %q should say the lane was opened", first.String())
	}
	if !strings.Contains(second.String(), "(re-entered)") {
		t.Errorf("second item output %q should say the lane was re-entered", second.String())
	}
}
