package lane

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/worktree"
)

// WorktreesDir is the repo-relative folder that holds every lane's item
// worktrees, one subfolder per lane. It sits beside, not inside, the legacy
// track worktrees at .claude/worktrees/<track-id>, which stay where they are.
const WorktreesDir = ".claude/worktrees/lanes"

// beforeCut runs between the branch check and the cut, so a test can play a
// second process in that window. Production code never sets it.
var beforeCut = func() {}

// afterItemLock runs in Begin once it holds the item lock and before it
// reads or writes the record, so a test can play a launch that arrives while
// a start holds the lock and has not yet written its entry. Production code
// never sets it.
var afterItemLock = func() {}

// ErrNoRepo reports that the project root is not a git work tree with a
// commit, so there is nothing to cut a branch from. Callers start the item
// with no lane.
var ErrNoRepo = errors.New("lane: project is not a git repository with a commit")

// OpenRequest names the item to open a lane entry for.
type OpenRequest struct {
	// RepoRoot is any checkout of the repository; Open resolves the main one.
	RepoRoot   string
	WipnoteDir string
	// LaneID is the item's track id, or the item's own id when it has none.
	LaneID    string
	ItemID    string
	Kind      string
	AuthorRun models.AuthorRun
	// BoundOnly opens the lane only when the record already holds the item's
	// entry or its lane pending marker; otherwise Begin returns ErrNotBound.
	// Both are read under the item lock, so a concurrent start that opens
	// the lane and clears the marker cannot make this start skip the lock
	// (feat-7e33d2ab third review).
	BoundOnly bool
}

// ErrNotBound reports that a BoundOnly open found neither an entry nor a
// pending marker for the item: it was started before lanes and keeps its
// current branch.
var ErrNotBound = errors.New("lane: item has no lane entry and no pending marker")

// OpenResult is the entry Open produced and how to undo it.
type OpenResult struct {
	Lane *models.Lane
	Item models.LaneItem
	// Created is true when this call added the item's entry to the lane.
	Created bool

	store       *Store
	repoRoot    string
	gitCommon   string
	absWorktree string
	newWorktree bool
	// createdBranch names the branch this call made, set the moment git
	// made it, so a rollback that runs before the record is written still
	// deletes it (feat-7e33d2ab review). It stays "" for a branch that was
	// already there.
	createdBranch string
	// createdAt is the commit createdBranch was made at: the lane base, or the
	// tip of a deleted branch that this call brought back. The undo compares
	// with it, so only somebody else's commit counts as a moved branch.
	createdAt string
	// newLaneRecord is true when this call's record write made the record.
	newLaneRecord bool
	// clearedPending is true when the record write removed the item's lane
	// pending marker, so a rollback puts it back.
	clearedPending bool
	// release drops the item lock; nil once Commit or Rollback ran.
	release func()
}

// AbsWorktree is the item's worktree on this host.
func (r *OpenResult) AbsWorktree() string { return r.absWorktree }

// WorktreeRel is the repo-relative worktree path for an item in a lane.
func WorktreeRel(laneID, itemID string) string {
	return path.Join(WorktreesDir, slugify(laneID), slugify(itemID))
}

// WorktreeAbs is the host path of rel, a repo-relative lane worktree, under
// the main checkout of the repository that holds dir.
func WorktreeAbs(dir, rel string) (string, error) {
	root, _, err := mainCheckout(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

// Open opens or re-enters the lane for req.LaneID and gives req.ItemID its own
// branch <kind>/<item-id> and worktree, cut from the default branch. It is
// Begin followed by Commit, for a caller with nothing to do under the lock.
func Open(req OpenRequest, w io.Writer) (*OpenResult, error) {
	res, err := Begin(req, w)
	if err != nil {
		return nil, err
	}
	res.Commit()
	return res, nil
}

// Begin opens or re-enters the lane like Open and keeps the item's lock. The
// cut point is the default branch's remote-tracking ref when a remote exists,
// else the local default branch: never HEAD, the track branch or another
// item's branch. The worktree is made first; a failure there writes no record.
//
// One lock per item, in the git dir, covers the branch check, the cut, the
// record write, the caller's status change and the undo: the caller must end
// with Commit or Rollback. A second start or a launcher of the same item
// waits, so it cannot re-enter a lane that a rollback then removes
// (feat-7e33d2ab re-review).
func Begin(req OpenRequest, w io.Writer) (*OpenResult, error) {
	if req.LaneID == "" || req.ItemID == "" || req.Kind == "" {
		return nil, fmt.Errorf("lane open: lane id, item id and kind are required")
	}
	repoRoot, gitCommon, err := mainCheckout(req.RepoRoot)
	if err != nil {
		return nil, err
	}
	res := &OpenResult{store: NewStore(req.WipnoteDir), repoRoot: repoRoot, gitCommon: gitCommon}
	if res.release, err = res.lockItem(req.ItemID); err != nil {
		return nil, fmt.Errorf("lane open %s: %w", req.ItemID, err)
	}
	afterItemLock()
	if err := res.open(&req); err != nil {
		res.Commit()
		return nil, err
	}
	res.report(w, req.LaneID)
	return res, nil
}

// open does Begin's work under the item lock.
func (r *OpenResult) open(req *OpenRequest) error {
	cur, err := r.laneFor(req)
	if err != nil {
		return err
	}
	if it := laneItem(cur, req.ItemID); it != nil && it.RollingBack {
		if cur, err = r.finishRollback(req.LaneID, *it); err != nil {
			return err
		}
	}
	if req.BoundOnly && (cur == nil || (cur.Item(req.ItemID) == nil && !cur.IsPending(req.ItemID))) {
		return ErrNotBound
	}
	var entry models.LaneItem
	if cur != nil && cur.Item(req.ItemID) != nil {
		entry = *cur.Item(req.ItemID)
	} else {
		if entry, err = newEntry(r.repoRoot, *req); err != nil {
			return err
		}
		r.Created = true
	}
	if err := r.ensureWorktree(&entry); err != nil {
		_, _ = r.undoGit(entry)
		return err
	}
	if err := r.record(*req, entry); err != nil {
		_, _ = r.undoGit(entry)
		return err
	}
	return nil
}

// laneFor reads req.LaneID's lane under the item lock. It first moves into
// that lane any entry or pending marker for the item that another lane still
// holds. A track change moves them itself (MoveItem), but a crash or a failed
// write in the middle of that move can leave a copy in the old lane. The
// lane of the item's current track wins, so the start re-enters the entry
// with its branch, worktree, pull request and stage, and the old copy is
// removed (feat-7e33d2ab tenth review).
func (r *OpenResult) laneFor(req *OpenRequest) (*models.Lane, error) {
	if _, err := r.store.gatherItem(req.ItemID, req.LaneID); err != nil {
		return nil, err
	}
	cur, err := r.store.Read(req.LaneID)
	if err != nil && !errors.Is(err, ErrNoLane) {
		return nil, err
	}
	return cur, nil
}

// laneItem returns l's entry for itemID, or nil when l is nil or has none.
func laneItem(l *models.Lane, itemID string) *models.LaneItem {
	if l == nil {
		return nil
	}
	return l.Item(itemID)
}

// Commit keeps what Begin did and releases the item lock. It is safe to call
// more than once.
func (r *OpenResult) Commit() {
	if r.release != nil {
		r.release()
		r.release = nil
	}
}

// lockItem takes the item's lock. It lives in the git common dir because the
// branch it guards belongs to the repository, not to one store. It is the
// strict lock: a start that cannot exclude other processes fails, since an
// in-process mutex alone would let two processes cut and undo the same
// branch at once (feat-7e33d2ab re-review).
func (r *OpenResult) lockItem(itemID string) (release func(), err error) {
	return lockItemIn(r.gitCommon, itemID)
}

// newEntry builds the entry for an item that has none: its branch name, its
// worktree path and the default-branch commit it is cut from.
func newEntry(repoRoot string, req OpenRequest) (models.LaneItem, error) {
	baseRef, err := worktree.StartRef(repoRoot)
	if err != nil {
		return models.LaneItem{}, fmt.Errorf("lane open %s: %w", req.ItemID, err)
	}
	sha, err := worktree.ResolveCommit(repoRoot, baseRef)
	if err != nil {
		return models.LaneItem{}, fmt.Errorf("lane open %s: %w", req.ItemID, err)
	}
	branch, err := gitlink.BranchName(repoRoot, req.ItemID, req.Kind, models.ItemBranch(req.Kind, req.ItemID), sha)
	if err != nil {
		return models.LaneItem{}, fmt.Errorf("lane open %s: %w", req.ItemID, err)
	}
	return models.LaneItem{
		ItemID:    req.ItemID,
		Kind:      req.Kind,
		Branch:    branch,
		Worktree:  WorktreeRel(req.LaneID, req.ItemID),
		BaseRef:   baseRef,
		BaseSHA:   sha,
		StartedAt: time.Now().UTC(),
	}, nil
}

// ensureWorktree checks the entry's worktree, or makes it when it is missing
// from disk. A first start refuses an item branch or a path that already
// exists, even a worktree on the item's branch: no lane entry says what that
// branch holds or where it was cut from, so it must be adopted, not taken
// over (feat-7e33d2ab re-review). A re-entry accepts only a registered git
// worktree on the branch its record binds, and attaches to that branch when
// the worktree is gone. The branch is made with `git branch` before the
// worktree, so this call knows it made it.
func (r *OpenResult) ensureWorktree(entry *models.LaneItem) error {
	r.absWorktree = filepath.Join(r.repoRoot, filepath.FromSlash(entry.Worktree))
	_, statErr := os.Lstat(r.absWorktree)
	exists := branchExists(r.repoRoot, entry.Branch)
	if r.Created && (statErr == nil || exists) {
		return errNeedsAdopt(entry)
	}
	if statErr == nil {
		return r.checkWorktree(*entry)
	}
	if !exists {
		beforeCut()
		// A branch that completion deleted comes back where it was, so its
		// pushed commits come back with it.
		start := entry.BaseSHA
		if entry.DeletedTip != "" {
			start = entry.DeletedTip
		}
		if err := worktree.CreateBranch(r.repoRoot, entry.Branch, start); err != nil {
			if branchExists(r.repoRoot, entry.Branch) {
				return errNeedsAdopt(entry)
			}
			return fmt.Errorf("lane open %s: %w", entry.ItemID, err)
		}
		r.createdBranch, r.createdAt = entry.Branch, start
		if entry.DeletedUpstream != "" {
			// The remote branch can be gone by now. The lane works without it.
			_ = worktree.SetUpstream(r.repoRoot, entry.Branch, entry.DeletedUpstream)
		}
	}
	resolved, created, err := worktree.AddWorktree(r.repoRoot, r.absWorktree, entry.Branch, entry.BaseSHA)
	if err != nil {
		return fmt.Errorf("lane open %s: %w", entry.ItemID, err)
	}
	r.newWorktree = created
	if !created {
		// The branch is already checked out in another managed worktree:
		// record where it really is, relative to the repo root.
		rel, relErr := repoRelative(r.repoRoot, resolved)
		if relErr != nil {
			return fmt.Errorf("lane open %s: %w", entry.ItemID, relErr)
		}
		entry.Worktree = rel
		r.absWorktree = resolved
	}
	return nil
}

// checkWorktree accepts an existing path only when git lists it as the
// worktree checked out on the entry's branch.
func (r *OpenResult) checkWorktree(entry models.LaneItem) error {
	if on := worktree.WorktreeOnBranch(r.repoRoot, entry.Branch); on != "" && samePath(on, r.absWorktree) {
		return nil
	}
	return fmt.Errorf("lane open %s: %s exists but is not a git worktree on branch %s; move it aside and start again",
		entry.ItemID, entry.Worktree, entry.Branch)
}

// errNeedsAdopt refuses a first start that finds the item's branch or
// worktree already there. The adopt command comes in a later slice.
func errNeedsAdopt(entry *models.LaneItem) error {
	return fmt.Errorf("lane open %s: branch %s or worktree %s already exists and no lane entry binds it to %s; "+
		"the branch must be adopted into the lane, or renamed or removed, before %s can start",
		entry.ItemID, entry.Branch, entry.Worktree, entry.ItemID, entry.ItemID)
}

func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// record writes the entry into the lane under its lock and reopens a lane
// that had landed or been abandoned.
func (r *OpenResult) record(req OpenRequest, entry models.LaneItem) error {
	err := r.store.Update(req.LaneID, func(l *models.Lane) error {
		// Decide here, under the record lock, whether this call makes the
		// record: a read before the lock can miss a record `lane open` makes
		// in between, and a rollback would then delete it (feat-7e33d2ab).
		r.newLaneRecord = l.CreatedAt.IsZero()
		r.clearedPending = l.ClearPending(entry.ItemID)
		l.State = models.LaneOpen
		l.UpdatedAt = time.Now().UTC()
		if it := l.Item(entry.ItemID); it != nil {
			it.Worktree = entry.Worktree
			it.DeletedTip, it.DeletedUpstream = "", "" // the branch is back
			addRun(it, req.AuthorRun)
		} else {
			addRun(&entry, req.AuthorRun)
			l.Items = append(l.Items, entry)
		}
		r.Lane = l
		r.Item = *l.Item(entry.ItemID)
		return nil
	})
	if err != nil {
		return fmt.Errorf("lane open %s: write record: %w", entry.ItemID, err)
	}
	return nil
}

func addRun(it *models.LaneItem, run models.AuthorRun) {
	if run.Harness == "" {
		return
	}
	for _, r := range it.AuthorRuns {
		if r == run {
			return
		}
	}
	it.AuthorRuns = append(it.AuthorRuns, run)
}

func (r *OpenResult) report(w io.Writer, laneID string) {
	verb := "re-entered"
	if r.newLaneRecord {
		verb = "opened"
	}
	fmt.Fprintf(w, "  Lane: %s (%s)\n", laneID, verb)
	fmt.Fprintf(w, "  Branch: %s\n", r.Item.Branch)
	fmt.Fprintf(w, "  Worktree: %s\n", r.Item.Worktree)
	fmt.Fprintf(w, "  Base: %s @ %s\n", r.Item.BaseRef, shortSHA(r.Item.BaseSHA))
}

// mainCheckout resolves the main working tree of the repository holding dir,
// so a start run from inside a lane worktree still cuts from, and records
// paths against, the main checkout. It also returns the git common dir.
func mainCheckout(dir string) (root, common string, err error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", "", ErrNoRepo
	}
	if exec.Command("git", "-C", dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}").Run() != nil {
		return "", "", ErrNoRepo
	}
	common = strings.TrimSpace(string(out))
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), common, nil
	}
	return dir, common, nil
}

func branchExists(repoRoot, branch string) bool {
	return exec.Command("git", "-C", repoRoot, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

// repoRelative returns p relative to repoRoot with forward slashes, resolving
// symlinks on both so a /var vs /private/var spelling cannot leak through.
func repoRelative(repoRoot, p string) (string, error) {
	root, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if err := models.ValidateRepoRelative(rel); err != nil {
		return "", err
	}
	return rel, nil
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
