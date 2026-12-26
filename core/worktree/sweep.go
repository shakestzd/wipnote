package worktree

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// MergedPatch is a branch whose changes are in the default branch as patches.
const MergedPatch = "merged (patch)"

// archivePrefix holds the tip of every swept branch, so none is ever lost.
const archivePrefix = "refs/wipnote-archive/"

// SweptBranch is one local branch and what the sweep does with it.
type SweptBranch struct {
	Name    string
	Tip     string
	Merged  string // empty when the branch was kept before asking
	Delete  bool   // to be deleted, or deleted when the sweep applied
	Reason  string // why it is kept
	Archive string // the ref that saves the tip
	path    string // the worktree that has it checked out
}

// ghOpenPRs maps each head branch of an open pull request to its number. A var
// so tests can stand in for the network.
var ghOpenPRs = defaultGhOpenPRs

// openPRLimit is how many open pull requests one query returns at most. A full
// answer may be cut short, so it counts as no answer.
const openPRLimit = 1000

func defaultGhOpenPRs(repoRoot string) (map[string]int, error) {
	if on, err := githubRemote(repoRoot); err != nil || !on {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := ghIn(ctx, repoRoot, "pr", "list", "--state", "open",
		"--limit", fmt.Sprint(openPRLimit), "--json", "number,headRefName")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	var prs []struct {
		Number      int    `json:"number"`
		HeadRefName string `json:"headRefName"`
	}
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	if len(prs) >= openPRLimit {
		return nil, fmt.Errorf("gh pr list: %d or more open pull requests", openPRLimit)
	}
	byBranch := map[string]int{}
	for _, pr := range prs {
		byBranch[pr.HeadRefName] = pr.Number
	}
	return byBranch, nil
}

// SweepBranches lists the local branches and, when apply is set, deletes those
// merged into the default branch that nothing holds. It never touches remotes.
func SweepBranches(repoRoot string, apply bool, load func() (Guards, error)) ([]SweptBranch, error) {
	guards, err := load()
	if err != nil {
		return nil, err
	}
	branches, err := localBranches(repoRoot)
	if err != nil {
		return nil, err
	}
	defaultRef := DefaultRef(repoRoot)
	prs, prErr := ghOpenPRs(repoRoot)
	for i := range branches {
		b := &branches[i]
		b.Reason = sweepKeepReason(repoRoot, defaultRef, b, sweepHeld(guards, b.Name, prs, prErr))
		b.Delete = b.Reason == ""
	}
	if !apply {
		return branches, nil
	}
	for i := range branches {
		b := &branches[i]
		if !b.Delete {
			continue
		}
		why := recheckSwept(repoRoot, b.Name, load)
		if why == "" {
			why = dropSwept(repoRoot, b)
		}
		b.Delete, b.Reason = why == "", why
	}
	return branches, nil
}

// localBranches lists the local branches. A name that only points at another
// branch is left out: deleting it would delete the branch it points at.
func localBranches(repoRoot string) ([]SweptBranch, error) {
	out, err := git(repoRoot, "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(worktreepath)%00%(symref)", "refs/heads")
	if err != nil {
		return nil, fmt.Errorf("git for-each-ref: %w: %s", err, out)
	}
	var branches []SweptBranch
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.Split(line, "\x00"); len(f) == 4 && f[3] == "" {
			branches = append(branches, SweptBranch{
				Name: strings.TrimPrefix(f[0], "refs/heads/"), Tip: f[1], path: f[2]})
		}
	}
	return branches, nil
}

// recheckSwept reads the guards and the open pull requests again just before a
// delete: both can change while the sweep deletes other branches.
func recheckSwept(repoRoot, branch string, load func() (Guards, error)) string {
	guards, err := load()
	if err != nil {
		return "guard check failed: " + firstLine(err.Error())
	}
	prs, prErr := ghOpenPRs(repoRoot)
	return sweepHeld(guards, branch, prs, prErr)
}

// sweepHeld says which unfinished item or open pull request needs the branch,
// or returns "". Clean's guard rule applies without the worker lookup: a branch
// with no worktree has no folder for a delegate worker to hold.
func sweepHeld(g Guards, branch string, prs map[string]int, prErr error) string {
	g.WorkerHolding = nil
	if held := g.held(&Entry{Branch: branch}); held != "" {
		return held
	}
	if prs[branch] != 0 {
		return fmt.Sprintf("open pull request #%d", prs[branch])
	}
	if prErr != nil {
		return "cannot check for an open pull request: " + firstLine(prErr.Error())
	}
	return ""
}

// sweepKeepReason says why the branch stays, or "" after setting b.Merged. held
// is what sweepHeld said.
func sweepKeepReason(repoRoot, defaultRef string, b *SweptBranch, held string) string {
	protected := protectReason(repoRoot, defaultRef, &Entry{Branch: b.Name, Head: b.Tip})
	switch busy := midOperation(repoRoot, b.Name); {
	case protected == "default branch":
		return protected
	case b.path != "":
		return "checked out in " + b.path
	case busy != "":
		return busy
	case held != "":
		return held
	case protected != "":
		return protected
	case defaultRef == "":
		return "no default branch to compare with"
	}
	var err error
	b.Merged, err = mergedState(repoRoot, defaultRef, b.Name, b.Tip)
	if b.Merged == MergedNot && patchMerged(repoRoot, defaultRef, b.Tip) {
		b.Merged = MergedPatch
	}
	if b.Merged != MergedNot {
		b.Archive = archivePrefix + b.Name + "/" + b.Tip
		return ""
	}
	if err != nil {
		return MergedNot + " (" + prFailed(err) + ")"
	}
	return MergedNot
}

// dropSwept saves the tip and deletes the branch, or says why it did not.
// Every tip is saved, even one that is pushed or in the default branch. A fetch
// can prune a remote-tracking ref or bring in a force-pushed default branch.
func dropSwept(repoRoot string, b *SweptBranch) string {
	// A symbolic ref of that name must not send the write to another ref.
	if out, err := git(repoRoot, "update-ref", "--no-deref", b.Archive, b.Tip); err != nil {
		b.Archive = ""
		return "cannot archive the tip: " + firstLine(out)
	}
	return deleteBranch(repoRoot, b.Name, b.Tip)
}
