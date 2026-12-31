package session

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// prLookupLimit bounds the pull request lookup of a whole list, git reads
// included: list must answer when GitHub is slow.
const prLookupLimit = 5 * time.Second

// addPRs reads the pull request of every row that has a branch of its own, in
// one lookup, sets the row's group by it and keeps it in the run folder. When
// the lookup fails, the rows keep their state's own group and the kept copies
// stay as they are: not knowing is no reason to forget.
func addPRs(ctx context.Context, d Deps, rows []Row, recs []delegationledger.Record) {
	if d.PRStates == nil || len(rows) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, prLookupLimit)
	defer cancel()
	targets := prTargets(ctx, d, recs)
	var branches []string
	seen := map[string]bool{}
	for _, row := range rows {
		target := targets[row.Run]
		if target == nil {
			continue
		}
		target.before = keptPR(target.folder)
		if seen[target.branch] {
			continue
		}
		seen[target.branch] = true
		branches = append(branches, target.branch)
	}
	if len(branches) == 0 {
		return
	}
	states, err := d.PRStates(ctx, branches)
	if err != nil {
		return
	}
	for i := range rows {
		row := &rows[i]
		target := targets[row.Run]
		if target == nil {
			continue
		}
		prs, present := states[target.branch]
		if present && prs == nil {
			row.PR = keptPR(target.folder)
		} else {
			row.PR = prForRun(prs, target.start, target.end)
			savePR(d, *row, target.before)
		}
		row.Group = GroupFor(row.State, row.PR)
	}
}

type prTarget struct {
	branch     string
	start, end time.Time
	folder     *runstore.RunFolder
	before     PRState
}

type prRun struct {
	id       string
	start    time.Time
	folder   *runstore.RunFolder
	worktree string
	branch   string
}

// The ledger orders runs by start. Resumes inherit the original start even
// after cleanup removes the original folder. A broken chain has no cutoff.
func prTargets(ctx context.Context, d Deps, recs []delegationledger.Record) map[string]*prTarget {
	runs := loadPRRuns(d.Store, recs)
	if len(runs) == 0 {
		return nil
	}
	owner := filepath.Dir(filepath.Dir(d.Store.Root())) // <owner>/.wipnote/delegate
	branches := worktreeBranches(ctx, paths.CodeRoot(owner))
	owners := folderOwners(runs)
	targets := map[string]*prTarget{}
	byBranch := map[string][]time.Time{}
	for _, r := range runs {
		branch := ownBranch(branches, owners, r.worktree, r.branch, r.start)
		if branch == "" {
			continue
		}
		targets[r.id] = &prTarget{branch: branch, start: r.start, folder: r.folder}
		byBranch[branch] = append(byBranch[branch], r.start)
	}
	for _, times := range byBranch {
		slices.SortFunc(times, time.Time.Compare)
	}
	for _, target := range targets {
		times := byBranch[target.branch]
		i := sort.Search(len(times), func(i int) bool { return times[i].After(target.start) })
		if i < len(times) {
			target.end = times[i]
		}
	}
	return targets
}

func loadPRRuns(store *runstore.Store, recs []delegationledger.Record) []prRun {
	starts := map[string]time.Time{}
	var runs []prRun
	for _, r := range recs {
		start := r.Started
		if r.ResumedFrom != "" {
			start = starts[r.ResumedFrom]
		}
		starts[r.ID] = start
		if start.IsZero() {
			continue
		}
		rf, info, err := loadInfo(store, r.ID)
		if err != nil || info.Worktree == "" {
			continue
		}
		runs = append(runs, prRun{
			id:       r.ID,
			start:    start,
			folder:   rf,
			worktree: realPath(info.Worktree),
			branch:   info.Branch,
		})
	}
	return runs
}

// folderOwners maps each worktree folder to the original start of the latest
// independent run that used it. Resumes share that start.
func folderOwners(runs []prRun) map[string]time.Time {
	owners := map[string]time.Time{}
	for _, r := range runs {
		if r.start.After(owners[r.worktree]) {
			owners[r.worktree] = r.start
		}
	}
	return owners
}

// Reopen after the lookup. Taking the session lock on a swept folder
// would recreate it. A newer PR observation wins over this lookup.
func savePR(d Deps, row Row, before PRState) {
	if row.PR == before && (row.Open || row.PR == PRNone) {
		return
	}
	rf, err := d.Store.Run(row.Run)
	if err != nil {
		return
	}
	updateObserved(rf, func(current Observed) (Observed, bool) {
		if current.PR != before || (row.Open && !runStillOpen(d, row.Run)) {
			return current, false
		}
		// A stop before the first PR can leave a live state in the folder.
		next := current
		if !row.Open {
			next.State, next.Detail = row.State, row.Detail
		}
		next.PR = row.PR
		return next, next != current
	})
}

// worktreeBranches reads all checkouts once. NUL separators keep paths literal.
// Git can still list a removed checkout until it prunes the worktree.
func worktreeBranches(ctx context.Context, root string) map[string]string {
	out, err := exec.CommandContext(ctx, "git", "-C", root, "worktree", "list", "--porcelain", "-z").Output()
	if err != nil {
		return nil
	}
	branches := map[string]string{}
	var dir string
	for field := range strings.SplitSeq(string(out), "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok {
			dir = path
		} else if branch, ok := strings.CutPrefix(field, "branch refs/heads/"); ok {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				branches[realPath(dir)] = branch
			}
		}
	}
	return branches
}

// A worker without its own checkout shares the caller's branch. A folder's
// live branch belongs only to the latest independent run in it (and resumes
// sharing its start); older runs and missing or detached checkouts use the
// branch recorded at spawn.
func ownBranch(branches map[string]string, owners map[string]time.Time, worktree, recorded string, start time.Time) string {
	if worktree == "" {
		return ""
	}
	if owner, ok := owners[worktree]; ok && start.Equal(owner) {
		if branch := branches[worktree]; branch != "" {
			return branch
		}
	}
	return recorded
}

// PullRequest holds the facts needed to match a branch to a run.
type PullRequest struct {
	State     PRState
	CreatedAt time.Time
}

// prForRun prefers an eligible open PR, then the most recently updated one.
func prForRun(prs []PullRequest, start, end time.Time) PRState {
	best := PRNone
	for _, pr := range prs {
		if pr.CreatedAt.Before(start) || (!end.IsZero() && !pr.CreatedAt.Before(end)) {
			continue
		}
		switch pr.State {
		case PROpen, PRApproved, PRQueued:
			return pr.State
		}
		if best == PRNone {
			best = pr.State
		}
	}
	return best
}
