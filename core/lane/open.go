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

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/worktree"
)

// WorktreesDir is the repo-relative folder that holds every lane's item
// worktrees, one subfolder per lane. It sits beside, not inside, the legacy
// track worktrees at .claude/worktrees/<track-id>, which stay where they are.
const WorktreesDir = ".claude/worktrees/lanes"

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
}

// OpenResult is the entry Open produced and how to undo it.
type OpenResult struct {
	Lane *models.Lane
	Item models.LaneItem
	// Created is true when this call added the item's entry to the lane.
	Created bool

	store         *Store
	repoRoot      string
	absWorktree   string
	newWorktree   bool
	newBranch     bool
	newLaneRecord bool
}

// WorktreeRel is the repo-relative worktree path for an item in a lane.
func WorktreeRel(laneID, itemID string) string {
	return path.Join(WorktreesDir, slugify(laneID), slugify(itemID))
}

// Open opens or re-enters the lane for req.LaneID and gives req.ItemID its own
// branch <kind>/<item-id> and worktree, cut from the default branch. The cut
// point is the default branch's remote-tracking ref when a remote exists, else
// the local default branch: never HEAD, the track branch or another item's
// branch. The worktree is made first; a failure there writes no record.
func Open(req OpenRequest, w io.Writer) (*OpenResult, error) {
	if req.LaneID == "" || req.ItemID == "" || req.Kind == "" {
		return nil, fmt.Errorf("lane open: lane id, item id and kind are required")
	}
	repoRoot, err := mainCheckout(req.RepoRoot)
	if err != nil {
		return nil, err
	}
	store := NewStore(req.WipnoteDir)
	cur, err := store.Read(req.LaneID)
	if err != nil && !errors.Is(err, ErrNoLane) {
		return nil, err
	}
	res := &OpenResult{store: store, repoRoot: repoRoot, newLaneRecord: cur == nil}

	var entry models.LaneItem
	if cur != nil && cur.Item(req.ItemID) != nil {
		entry = *cur.Item(req.ItemID)
	} else {
		if entry, err = newEntry(repoRoot, req); err != nil {
			return nil, err
		}
		res.Created = true
	}
	if err := res.ensureWorktree(&entry); err != nil {
		return nil, err
	}
	if err := res.record(req, entry); err != nil {
		_ = res.undoGit()
		return nil, err
	}
	res.report(w, req.LaneID)
	return res, nil
}

// newEntry builds the entry for an item that has none: its branch name, its
// worktree path and the default-branch commit it is cut from.
func newEntry(repoRoot string, req OpenRequest) (models.LaneItem, error) {
	baseRef := worktree.DefaultRef(repoRoot)
	if baseRef == "" {
		return models.LaneItem{}, fmt.Errorf(
			"lane open %s: no default branch found (origin/HEAD, origin/main, origin/master, main or master)", req.ItemID)
	}
	sha, err := worktree.ResolveCommit(repoRoot, baseRef)
	if err != nil {
		return models.LaneItem{}, fmt.Errorf("lane open %s: %w", req.ItemID, err)
	}
	return models.LaneItem{
		ItemID:    req.ItemID,
		Kind:      req.Kind,
		Branch:    models.ItemBranch(req.Kind, req.ItemID),
		Worktree:  WorktreeRel(req.LaneID, req.ItemID),
		BaseRef:   baseRef,
		BaseSHA:   sha,
		StartedAt: time.Now().UTC(),
	}, nil
}

// ensureWorktree makes the entry's worktree when it is missing from disk. A
// new branch is cut from the entry's base SHA; passing the SHA rather than the
// remote-tracking ref keeps git from setting the item branch to track main.
func (r *OpenResult) ensureWorktree(entry *models.LaneItem) error {
	r.absWorktree = filepath.Join(r.repoRoot, filepath.FromSlash(entry.Worktree))
	if _, err := os.Stat(r.absWorktree); err == nil {
		return nil
	}
	r.newBranch = !branchExists(r.repoRoot, entry.Branch)
	resolved, created, err := worktree.AddWorktree(r.repoRoot, r.absWorktree, entry.Branch, entry.BaseSHA)
	if err != nil {
		if r.newBranch && branchExists(r.repoRoot, entry.Branch) {
			_ = worktree.DeleteBranch(r.repoRoot, entry.Branch)
		}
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

// record writes the entry into the lane under its lock and reopens a lane
// that had landed or been abandoned.
func (r *OpenResult) record(req OpenRequest, entry models.LaneItem) error {
	err := r.store.Update(req.LaneID, func(l *models.Lane) error {
		l.State = models.LaneOpen
		l.UpdatedAt = time.Now().UTC()
		if it := l.Item(entry.ItemID); it != nil {
			it.Worktree = entry.Worktree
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

// Rollback undoes what Open did: the entry it added, the record it created,
// and the worktree and branch it made. A re-entry has nothing to undo.
func (r *OpenResult) Rollback() error {
	if !r.Created {
		return nil
	}
	laneID := r.Lane.TrackID
	err := r.store.Update(laneID, func(l *models.Lane) error {
		kept := l.Items[:0]
		for _, it := range l.Items {
			if it.ItemID != r.Item.ItemID {
				kept = append(kept, it)
			}
		}
		l.Items = kept
		return nil
	})
	if err == nil && r.newLaneRecord {
		err = r.store.Remove(laneID)
	}
	return errors.Join(err, r.undoGit())
}

// undoGit removes the worktree and branch this call created, and nothing
// that existed before it.
func (r *OpenResult) undoGit() error {
	var errs []error
	if r.newWorktree {
		errs = append(errs, worktree.RemoveManagedWorktree(r.repoRoot, r.absWorktree))
	}
	if r.newBranch && branchExists(r.repoRoot, r.Item.Branch) {
		errs = append(errs, worktree.DeleteBranch(r.repoRoot, r.Item.Branch))
	}
	return errors.Join(errs...)
}

// mainCheckout resolves the main working tree of the repository holding dir,
// so a start run from inside a lane worktree still cuts from, and records
// paths against, the main checkout.
func mainCheckout(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", ErrNoRepo
	}
	if exec.Command("git", "-C", dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}").Run() != nil {
		return "", ErrNoRepo
	}
	common := strings.TrimSpace(string(out))
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), nil
	}
	return dir, nil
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
