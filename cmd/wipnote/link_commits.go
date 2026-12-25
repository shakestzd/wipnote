package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/slug"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/spf13/cobra"
)

func linkCommitsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "commits [id]",
		Short: "Read git and bring each item's commit links up to date",
		Long: `Reads the branches wipnote recorded for its items and links the commits git
has on them. After a rebase or squash merge it links the commit that landed on
the default branch, and drops a link to a commit it replaced once no branch or tag leads there.

With no id it covers every branch whose work has not landed yet.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			dir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			id := ""
			if len(args) == 1 {
				if id, err = workitem.ResolvePartialID(dir, args[0]); err != nil {
					return err
				}
			}
			return refreshCommitLinks(os.Stdout, dir, id)
		},
	}
}

// refreshCommitLinks makes the committed_in edges follow git for onlyID, or
// for every branch not landed yet when it is empty.
func refreshCommitLinks(w io.Writer, wipnoteDir, onlyID string) error {
	owner := filepath.Dir(wipnoteDir)
	repoRoot := paths.CodeRoot(owner)
	// One refresh at a time: two would both add the same missing edge.
	release, err := filelock.GuardStrict(filepath.Join(wipnoteDir, gitlink.FileName+".refresh"))
	if err != nil {
		return err
	}
	defer release()
	branches, err := gitlink.Branches(owner)
	if err != nil {
		return err
	}
	p, err := workitem.Open(wipnoteDir, "claude-code")
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}
	defer p.Close()
	for _, b := range branches {
		if onlyID != "" && b.ItemID != onlyID || onlyID == "" && gitlink.Settled(repoRoot, b) {
			continue
		}
		own, landed, updated := gitlink.Commits(repoRoot, b)
		if err := relink(w, p, wipnoteDir, repoRoot, updated, own, landed); err != nil {
			return err
		}
		if err := gitlink.Save(owner, b, updated); err != nil {
			return err
		}
	}
	return nil
}

// relink adds an edge for each commit of b and drops the edges to commits that
// these replaced. Other edges stay: another branch or a person may have made
// them.
func relink(w io.Writer, p *workitem.Project, wipnoteDir, repoRoot string, b gitlink.Branch, own, landed []string) error {
	id, commits := b.ItemID, slices.Concat(own, landed)
	path, col := workitem.NodePath(wipnoteDir, id), resolveCollection(p, id)
	if path == "" || col == nil {
		return nil
	}
	node, err := htmlparse.ParseFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", id, err)
	}
	reachable := false
	for _, sha := range commits {
		if gitlink.Unreachable(repoRoot, sha) {
			continue
		}
		reachable = true
		full, msg, added, err := writeCommitEdge(col, node, id, repoRoot, sha)
		if err != nil {
			return err
		}
		if added {
			fmt.Fprintf(w, "Linked: %s → %s (%s)\n", slug.Truncate(full, 12), id, msg)
		}
	}
	if !reachable {
		return nil
	}
	// A commit of this branch is replaced once all of the branch landed. A
	// commit that is not on it any more was amended or rebased when one of the
	// branch's commits has its author stamp.
	replaced := func(sha string) bool {
		if slices.Contains(own, sha) {
			return b.Landed
		}
		stamp := gitlink.Stamp(repoRoot, sha)
		return stamp != "" && slices.ContainsFunc(commits, func(c string) bool { return gitlink.Stamp(repoRoot, c) == stamp })
	}
	for _, e := range node.Edges[string(RelCommittedIn)] {
		if !replaced(e.TargetID) || !gitlink.Unreachable(repoRoot, e.TargetID) {
			continue
		}
		if _, _, err := col.RemoveEdge(id, e.TargetID, RelCommittedIn); err != nil {
			return err
		}
		fmt.Fprintf(w, "Dropped: %s → %s (no branch or tag holds it)\n", slug.Truncate(e.TargetID, 12), id)
	}
	return nil
}
