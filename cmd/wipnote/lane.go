package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
)

// wiStartLane is set by --lane on the start sub-command. Features and bugs
// always get a lane; a spike gets one only when asked, since most spikes
// carry no code.
var wiStartLane bool

// initLaneCommitSeam routes lane record writes to the commit queue, like the
// claim ledger: core/lane may not import internal/commitqueue.
func initLaneCommitSeam() {
	gitlink.OnCommit = func(wipnoteDir, relPath string) {
		persistLedgerWrite(wipnoteDir, relPath, "wipnote: record git branches", "branches", "git branch record commit")
	}
	lane.OnCommit = func(wipnoteDir, relPath, action string) {
		persistLedgerWrite(wipnoteDir, relPath, "wipnote: record lane "+action, "lane", "lane record commit")
	}
}

// laneKindOnStart reports whether starting an item of typeName opens a lane.
func laneKindOnStart(typeName string) bool {
	switch typeName {
	case "feature", "bug":
		return true
	case "spike":
		return wiStartLane
	}
	return false
}

// openItemLane opens or re-enters the lane for an item and returns the open
// result plus what it printed. The result holds the item's lane lock: the
// caller ends it with Commit or Rollback. It returns a nil result, and no
// error, when the item gets no lane:
//   - the project has no git commit to cut from: a start that is not explicit
//     writes a lane pending marker, and the note says the next start opens one;
//   - (unless explicit) the item is already in progress with no lane entry
//     and no pending marker: it was started before lanes existed and keeps
//     its current branch until the owner adopts it.
//
// The entry and the marker are read under the item lock (lane.BoundOnly).
// Read before it, a concurrent start could open the lane and clear the marker
// in between, and this start would then skip the lock (feat-7e33d2ab third
// review).
func openItemLane(dir string, col *workitem.Collection, typeName, id string, explicit bool) (*lane.OpenResult, string, error) {
	node, err := col.Get(id)
	if err != nil {
		return nil, "", err
	}
	laneID := node.TrackID
	if laneID == "" {
		laneID = id
	}
	boundOnly := !explicit && node.Status == models.StatusInProgress
	laneStartWindow()
	var out bytes.Buffer
	res, err := lane.Begin(lane.OpenRequest{
		RepoRoot:   paths.CodeRoot(filepath.Dir(dir)),
		WipnoteDir: dir,
		LaneID:     laneID,
		ItemID:     id,
		Kind:       typeName,
		AuthorRun:  models.AuthorRun{Harness: currentHarness()},
		BoundOnly:  boundOnly,
	}, &out)
	switch {
	case errors.Is(err, lane.ErrNotBound):
		return nil, "", nil
	case errors.Is(err, lane.ErrNoRepo):
		return noRepoLane(lane.NewStore(dir), typeName, laneID, id, explicit, boundOnly)
	case err != nil:
		return nil, "", fmt.Errorf("cannot start %s %s: %w", typeName, id, err)
	}
	return res, strings.TrimRight(out.String(), "\n"), nil
}

// noRepoLane handles a start with no commit to cut from. A start that is not
// explicit writes the lane pending marker, so the next start opens the lane.
// A restart of an in-progress item marks it only when it was already marked:
// an item from before lanes keeps its branch. The marker is read and written
// in one locked record update, which sets it only while the item has no lane
// entry. A restart that races a start which opened the lane then leaves the
// record alone (feat-7e33d2ab fourth review).
func noRepoLane(store *lane.Store, typeName, laneID, id string, explicit, boundOnly bool) (*lane.OpenResult, string, error) {
	if explicit {
		return nil, "", nil
	}
	laneNoRepoWindow()
	marked, err := store.MarkPendingIfUnbound(laneID, id, boundOnly)
	if err != nil {
		return nil, "", fmt.Errorf("cannot start %s %s: record lane pending: %w", typeName, id, err)
	}
	if !marked {
		return nil, "", nil
	}
	return nil, "  Lane: none yet, the repo has no commit to cut a branch from; the next start opens one", nil
}

// laneNoRepoWindow runs in a start with no commit to cut from, before it
// writes the lane pending marker, so a test can play another start in that
// window. Production code never sets it.
var laneNoRepoWindow = func() {}

// laneStartWindow runs after a start has read the item and before it takes
// the item's lane lock, so a test can play a second start in that window.
// Production code never sets it.
var laneStartWindow = func() {}

func laneCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lane",
		Short: "Show and manage the lane (branch and worktree) each track's items live on",
	}
	cmd.AddCommand(
		laneSub("open <track-id|item-id>", "Open a track's lane, or an item's entry in its lane", runLaneOpen),
		laneSub("show <track-id|item-id>", "Show a lane: state, and each item's branch, worktree, base, pull request and stage", runLaneShow),
		laneSub("abandon <track-id|item-id>", "Mark a lane abandoned; its branches and worktrees stay in place", runLaneAbandon),
		&cobra.Command{
			Use:   "list",
			Short: "List every lane with its state and item count",
			Args:  cobra.NoArgs,
			RunE: func(*cobra.Command, []string) error {
				dir, err := findWipnoteDir()
				if err != nil {
					return err
				}
				return runLaneList(os.Stdout, dir)
			},
		},
	)
	return cmd
}

func laneSub(use, short string, run func(io.Writer, string, string) error) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			dir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			return run(os.Stdout, dir, args[0])
		},
	}
}

// runLaneOpen opens a track's lane record, or gives an item its entry,
// branch and worktree without changing the item's status. The track or item
// must exist in the store, so a typo never leaves an orphan lane record.
func runLaneOpen(w io.Writer, dir, ref string) error {
	p, err := workitem.Open(dir, "claude-code")
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}
	defer p.Close()
	if strings.HasPrefix(ref, "trk-") {
		if _, err := p.Tracks.Get(ref); err != nil {
			return fmt.Errorf("lane open: no track %s in this project: %w", ref, err)
		}
		_, created, err := lane.NewStore(dir).Ensure(ref)
		if err != nil {
			return err
		}
		verb := "re-entered"
		if created {
			verb = "opened"
		}
		fmt.Fprintf(w, "Lane: %s (%s)\n", ref, verb)
		return nil
	}
	typeName := inferNodeTypeFromID(ref)
	if typeName != "feature" && typeName != "bug" && typeName != "spike" {
		return fmt.Errorf("lane open: %s is not a track, feature, bug or spike id", ref)
	}
	res, out, err := openItemLane(dir, collectionFor(p, typeName), typeName, ref, true)
	if err != nil {
		return err
	}
	if res == nil {
		return fmt.Errorf("lane open %s: no git commit to cut a branch from", ref)
	}
	res.Commit()
	fmt.Fprintln(w, out)
	return nil
}

// resolveLane finds the lane for a track id, or the lane holding an item id.
func resolveLane(dir, ref string) (*models.Lane, error) {
	store := lane.NewStore(dir)
	if l, err := store.Read(ref); err == nil {
		return l, nil
	} else if !errors.Is(err, lane.ErrNoLane) {
		return nil, err
	}
	return store.FindByItem(ref)
}

// runLaneShow prints the lane's state and one block per active item.
func runLaneShow(w io.Writer, dir, ref string) error {
	l, err := resolveLane(dir, ref)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "Lane %s  state: %s  items: %d\n", l.TrackID, l.State, len(l.Items))
	for _, it := range l.Items {
		pr := "none"
		if it.PullRequest > 0 {
			pr = "#" + strconv.Itoa(it.PullRequest)
		}
		stage := string(it.LandStage)
		if stage == "" {
			stage = "none"
		}
		fmt.Fprintf(w, "\n  %s\n", it.ItemID)
		fmt.Fprintf(w, "    branch: %s\n", it.Branch)
		fmt.Fprintf(w, "    worktree: %s\n", it.Worktree)
		fmt.Fprintf(w, "    base: %s @ %s\n", it.BaseRef, it.BaseSHA)
		fmt.Fprintf(w, "    pr: %s  stage: %s\n", pr, stage)
	}
	return nil
}

// runLaneList prints one line per lane.
func runLaneList(w io.Writer, dir string) error {
	lanes, err := lane.NewStore(dir).List()
	if err != nil {
		return err
	}
	if len(lanes) == 0 {
		fmt.Fprintln(w, "No lanes.")
		return nil
	}
	for _, l := range lanes {
		fmt.Fprintf(w, "%-20s  %-9s  %d item(s)\n", l.TrackID, l.State, len(l.Items))
	}
	return nil
}

// runLaneAbandon marks a lane abandoned. It removes no branch or worktree:
// sweeping those is a separate, owner-confirmed step.
func runLaneAbandon(w io.Writer, dir, ref string) error {
	l, err := resolveLane(dir, ref)
	if err != nil {
		return err
	}
	if err := lane.NewStore(dir).SetState(l.TrackID, models.LaneAbandoned); err != nil {
		return err
	}
	fmt.Fprintf(w, "Lane %s abandoned. Its branches and worktrees are left in place.\n", l.TrackID)
	return nil
}
