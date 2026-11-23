package main

import (
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/slug"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/spf13/cobra"
)

// replacesProp names, on a repaired committed_in edge, the commit the edge
// pointed at before a rebase or amend rewrote it.
const replacesProp = "replaces"

func relinkCommitsCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "relink-commits [id]",
		Short: "Repair commit links that a rebase or amend left pointing at missing commits",
		Long: `A work item records its commits by hash. A rebase or an amend gives a commit a
new hash, so the recorded one stops existing.

This command finds each recorded commit that is no longer in the repository
and looks for the commit that replaced it: the one with the same subject and
the same author time, both of which a rebase keeps. It points the link at that
commit and notes the hash it replaces.

A link with no match stays as it is and is listed. A squash is the usual
cause: it folds the commit into another one. Lineage still finds the squash
commit when its message names the work item.

With an id it checks one work item, and without one every feature, bug and
spike. Completing an item runs the same repair for that item.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			return runRelinkCommits(cmd.OutOrStdout(), id, dryRun)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "say what would change and change nothing")
	return cmd
}

func runRelinkCommits(w io.Writer, itemID string, dryRun bool) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	repoRoot := paths.CodeRoot(filepath.Dir(wipnoteDir))
	if !isGitRepo(repoRoot) {
		return fmt.Errorf("relink-commits: %s is not a git repository", repoRoot)
	}
	files, err := relinkTargets(wipnoteDir, itemID)
	if err != nil {
		return err
	}
	p, err := workitem.Open(wipnoteDir, "claude-code")
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}
	defer p.Close()

	idx := &commitIndex{repoRoot: repoRoot}
	var total relinkResult
	for _, path := range files {
		node, perr := htmlparse.ParseFile(path)
		if perr != nil || len(node.Edges[string(RelCommittedIn)]) == 0 {
			continue
		}
		col := resolveCollection(p, node.ID)
		if col == nil {
			continue
		}
		total.add(relinkStaleCommits(w, col, idx, node, dryRun))
	}
	verb := "Repaired"
	if dryRun {
		verb = "Would repair"
	}
	fmt.Fprintf(w, "%s %d commit link(s). %d link(s) point at a missing commit with no match and were kept.\n", verb, total.repaired, total.unmatched)
	return nil
}

type relinkResult struct{ repaired, unmatched int }

func (r *relinkResult) add(o relinkResult) {
	r.repaired += o.repaired
	r.unmatched += o.unmatched
}

// relinkStaleCommits repairs node's committed_in edges whose commit is gone
// from the repo (feat-1ed82e6a). A stored hash is a hint: a rebase or amend
// rewrites it, and the subject and author time say which commit it became. An
// edge with no match is kept, since it is the only record of that commit.
func relinkStaleCommits(w io.Writer, col edgeCollection, idx *commitIndex, node *models.Node, dryRun bool) relinkResult {
	var res relinkResult
	added := map[string]bool{} // node is a snapshot, so links made in this run are tracked here
	for _, e := range node.Edges[string(RelCommittedIn)] {
		old := strings.TrimSpace(e.TargetID)
		if old == "" || idx.exists(old) {
			continue
		}
		next := idx.successor(e, node.ID)
		if next == "" {
			res.unmatched++
			fmt.Fprintf(w, "no match: %s links %s (%s)\n", node.ID, slug.Truncate(old, 12), e.Title)
			continue
		}
		res.repaired++
		fmt.Fprintf(w, "relink: %s %s → %s (%s)\n", node.ID, slug.Truncate(old, 12), slug.Truncate(next, 12), e.Title)
		if dryRun {
			continue
		}
		if !hasCommitEdge(node, next) && !added[next] {
			added[next] = true
			edge := models.Edge{TargetID: next, Relationship: RelCommittedIn, Title: e.Title, Since: e.Since,
				Properties: map[string]string{replacesProp: old}}
			if _, err := col.AddEdge(node.ID, edge); err != nil {
				fmt.Fprintf(w, "relink warning: %s: %v\n", node.ID, err)
				res.repaired--
				continue
			}
		}
		if _, _, err := col.RemoveEdge(node.ID, old, RelCommittedIn); err != nil {
			fmt.Fprintf(w, "relink warning: %s: %v\n", node.ID, err)
		}
	}
	return res
}

// commitIndex answers questions about the repo's commits for a relink run. It
// reads every ref's log once, the first time a successor is needed.
type commitIndex struct {
	repoRoot  string
	loaded    bool
	bySubject map[string][]indexedCommit
}

type indexedCommit struct {
	hash   string
	author time.Time
}

func (x *commitIndex) exists(hash string) bool {
	return exec.Command("git", "-C", x.repoRoot, "cat-file", "-e", hash+"^{commit}").Run() == nil
}

func (x *commitIndex) load() {
	if x.loaded {
		return
	}
	x.loaded, x.bySubject = true, map[string][]indexedCommit{}
	out, err := exec.Command("git", "-C", x.repoRoot, "log", "--all", "--format=%H%x1f%aI%x1f%s").Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.SplitN(line, "\x1f", 3)
		if len(f) != 3 {
			continue
		}
		at, _ := time.Parse(time.RFC3339, f[1])
		x.bySubject[f[2]] = append(x.bySubject[f[2]], indexedCommit{hash: f[0], author: at})
	}
}

// successor is the commit that replaced the missing commit of edge e, or "".
// The subject must match. Among those the author time decides. Without a
// recorded time, one single candidate whose subject names the item is taken:
// a subject alone ("wip", "fix tests") could match an unrelated commit.
func (x *commitIndex) successor(e models.Edge, itemID string) string {
	x.load()
	cands := x.bySubject[e.Title]
	if e.Title == "" || len(cands) == 0 {
		return ""
	}
	if !e.Since.IsZero() {
		var timed []indexedCommit
		for _, c := range cands {
			if sameWallClock(c.author, e.Since) {
				timed = append(timed, c)
			}
		}
		if len(timed) > 0 {
			return timed[0].hash // a cherry-pick onto two branches keeps one author time; any of them is the commit
		}
	}
	if len(cands) == 1 && strings.Contains(e.Title, itemID) {
		return cands[0].hash
	}
	return ""
}

// sameWallClock compares a commit's author time with an edge's recorded time.
// The record keeps no zone, so the commit's time is tried in its own zone, in
// UTC and in the local zone.
func sameWallClock(commit, recorded time.Time) bool {
	const layout = "2006-01-02T15:04:05"
	want := recorded.Format(layout)
	return commit.Format(layout) == want || commit.UTC().Format(layout) == want || commit.Local().Format(layout) == want
}

// relinkTargets lists the work item files to check: the one itemID names, or
// every feature, bug and spike.
func relinkTargets(wipnoteDir, itemID string) ([]string, error) {
	if itemID != "" {
		id, err := workitem.ResolvePartialID(wipnoteDir, itemID)
		if err != nil {
			return nil, err
		}
		path := workitem.NodePath(wipnoteDir, id)
		if path == "" {
			return nil, fmt.Errorf("%s %s not found", workitem.KindForID(id), id)
		}
		return []string{path}, nil
	}
	var files []string
	for _, sub := range []string{"features", "bugs", "spikes"} {
		_ = filepath.WalkDir(filepath.Join(wipnoteDir, sub), func(path string, d fs.DirEntry, werr error) error {
			if werr == nil && !d.IsDir() && strings.HasSuffix(path, ".html") {
				files = append(files, path)
			}
			return nil
		})
	}
	return files, nil
}
