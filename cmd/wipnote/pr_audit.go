package main

// `wipnote pr audit` maps every commit and changed file on a branch to a
// work item and lists what blocks a clean pull request, each with the
// command that fixes it (feat-a2deb179).

import (
	"fmt"
	"strings"
)

// Problem kinds. Each one names a reason a branch is not ready.
const (
	prProblemUnattributed = "unattributed"
	prProblemMultiItem    = "multi_item"
	prProblemFixupSubject = "fixup_subject"
	prProblemSplitItem    = "split_item"
	prProblemMergeCommit  = "merge_commit"
	prProblemDirtyTree    = "dirty_tree"
	prProblemNoReview     = "no_review"
	prProblemStaleReview  = "stale_review"
	prProblemEmptyRange   = "empty_range"
)

// prProblem is one thing to fix, with the command that fixes it.
type prProblem struct {
	Kind    string   `json:"kind"`
	Message string   `json:"message"`
	Fix     string   `json:"fix"`
	Commits []string `json:"commits,omitempty"`
}

// prItemRow is one work item with its commits and files.
type prItemRow struct {
	ID      string   `json:"id"`
	Title   string   `json:"title,omitempty"`
	Commits []string `json:"commits"`
	Files   []string `json:"files"`
}

// prFileRow is one changed file with the items whose commits touch it.
type prFileRow struct {
	Path  string   `json:"path"`
	Items []string `json:"items"`
}

// prAudit is the full audit of a branch.
type prAudit struct {
	Base        string          `json:"base"`
	MergeBase   string          `json:"merge_base"`
	Head        string          `json:"head"`
	Commits     []prCommit      `json:"commits"`
	Items       []prItemRow     `json:"items"`
	Files       []prFileRow     `json:"files"`
	ReviewState string          `json:"review_state"`
	Review      *prReviewRecord `json:"review,omitempty"`
	ReviewText  string          `json:"review_text"`
	Problems    []prProblem     `json:"problems"`
	Verdict     string          `json:"verdict"`
}

// buildPRAudit audits merge-base(base, HEAD)..HEAD in dir. store may be nil.
func buildPRAudit(dir, base string, store prStore) (*prAudit, error) {
	r, err := loadPRRange(dir, base)
	if err != nil {
		return nil, err
	}
	a := &prAudit{Base: r.Base, MergeBase: r.MergeBase, Head: r.Head, Commits: r.Commits, Problems: []prProblem{}}
	if a.Commits == nil {
		a.Commits = []prCommit{}
	}
	a.Items = prItemRows(r.Commits, store)
	changed, err := prChangedFiles(dir, r.MergeBase)
	if err != nil {
		return nil, err
	}
	a.Files = prFileRows(changed, r.Commits)
	if len(r.Commits) == 0 {
		a.Problems = append(a.Problems, prProblem{Kind: prProblemEmptyRange,
			Message: "the branch has no commits ahead of " + r.Base, Fix: "commit the work, or pass --base <branch>"})
	}
	a.Problems = append(a.Problems, prCommitProblems(r)...)
	a.Problems = append(a.Problems, prSplitProblems(a.Items)...)
	dirty, err := prDirtyEntries(dir)
	if err != nil {
		return nil, err
	}
	if len(dirty) > 0 {
		a.Problems = append(a.Problems, prProblem{
			Kind:    prProblemDirtyTree,
			Message: fmt.Sprintf("%d uncommitted or untracked paths", len(dirty)),
			Fix:     "git add <paths> && git commit --fixup=<commit>, or commit them under their work item",
		})
	}
	rs, err := findPRReview(dir, r)
	if err != nil {
		return nil, err
	}
	a.ReviewState, a.Review, a.ReviewText = rs.State, rs.Record, describePRReview(rs)
	a.Problems = append(a.Problems, prReviewProblems(rs)...)
	a.Verdict = prVerdict(a)
	return a, nil
}

// prCommitProblems lists the problems each commit has on its own.
func prCommitProblems(r *prRange) []prProblem {
	var out []prProblem
	rebase := "git rebase -i " + shortSHA(r.MergeBase)
	for _, c := range r.Commits {
		one := []string{c.Short}
		if len(c.Parents) > 1 {
			out = append(out, prProblem{prProblemMergeCommit, fmt.Sprintf("%s is a merge commit", c.Short),
				"git rebase " + r.Base + " (drops the merge and replays the branch)", one})
			continue
		}
		if _, isFixup := prFixupTarget(c.Subject); isFixup {
			out = append(out, prProblem{prProblemFixupSubject, fmt.Sprintf("%s %q is a fixup commit", c.Short, c.Subject),
				"wipnote pr tidy (folds it into the commit it targets)", one})
		} else if prIsWIP(c.Subject) {
			out = append(out, prProblem{prProblemFixupSubject, fmt.Sprintf("%s %q is a wip commit", c.Short, c.Subject),
				rebase + " and reword " + c.Short, one})
		}
		switch {
		case c.FixupOf != "":
			// A fixup is judged by its target, which has its own row.
		case len(c.IDs) == 0:
			out = append(out, prProblem{prProblemUnattributed, fmt.Sprintf("%s %q names no work item", c.Short, c.Subject),
				rebase + ", reword " + c.Short + " and add a Refs: <id> trailer", one})
		case c.Owner == "" && len(c.IDs) > 1:
			out = append(out, prProblem{prProblemMultiItem, fmt.Sprintf("%s names %d work items: %s", c.Short, len(c.IDs), strings.Join(c.IDs, ", ")),
				rebase + ", edit " + c.Short + " and split it into one commit per item", one})
		}
	}
	return out
}

// prSplitProblems flags each item spread over more than one commit.
func prSplitProblems(items []prItemRow) []prProblem {
	var out []prProblem
	for _, it := range items {
		if len(it.Commits) > 1 {
			out = append(out, prProblem{prProblemSplitItem,
				fmt.Sprintf("%s is spread over %d commits", it.ID, len(it.Commits)),
				"wipnote pr tidy", it.Commits})
		}
	}
	return out
}

// prReviewProblems flags a missing or stale review.
func prReviewProblems(rs prReviewStatus) []prProblem {
	fix := "get an adversarial review of the diff, then wipnote pr reviewed --by <reviewer> --findings N --fixed N"
	switch rs.State {
	case "none":
		return []prProblem{{Kind: prProblemNoReview, Message: "no review recorded for the current tree", Fix: fix}}
	case "stale":
		return []prProblem{{Kind: prProblemStaleReview, Message: "the recorded review is stale: " + describePRReview(rs), Fix: fix}}
	}
	return nil
}

// prItemRows builds one row per work item, in order of first commit.
func prItemRows(commits []prCommit, store prStore) []prItemRow {
	rows := []prItemRow{}
	index := map[string]int{}
	for _, c := range commits {
		if len(c.Parents) > 1 {
			continue // a merge is its own problem and belongs to no item
		}
		for _, id := range prCommitItems(c) {
			i, ok := index[id]
			if !ok {
				i = len(rows)
				index[id] = i
				rows = append(rows, prItemRow{ID: id, Title: prItemFor(store, id).Title})
			}
			rows[i].Commits = append(rows[i].Commits, c.Short)
			for _, f := range c.Files {
				rows[i].Files = appendUnique(rows[i].Files, f.Path)
			}
		}
	}
	return rows
}

// prFileRows maps each changed file to the items whose commits touch it.
func prFileRows(changed []string, commits []prCommit) []prFileRow {
	rows := make([]prFileRow, 0, len(changed))
	for _, path := range changed {
		row := prFileRow{Path: path, Items: []string{}}
		for _, c := range commits {
			for _, f := range c.Files {
				if f.Path != path {
					continue
				}
				for _, id := range prCommitItems(c) {
					row.Items = appendUnique(row.Items, id)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// prVerdict is the one-line summary.
func prVerdict(a *prAudit) string {
	if len(a.Problems) > 0 {
		return fmt.Sprintf("not ready: %d problems to fix", len(a.Problems))
	}
	return fmt.Sprintf("ready: %d commits, %d work items, review current", len(a.Commits), len(a.Items))
}

// prAuditGateError fails `pr audit --gate` when any problem is listed.
func prAuditGateError(a *prAudit, gate bool) error {
	if gate && len(a.Problems) > 0 {
		return fmt.Errorf("pr audit --gate: %s", a.Verdict)
	}
	return nil
}

func shortSHA(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}
