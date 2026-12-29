package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

const packGitTimeout = 3 * time.Second

type packRepo struct {
	ctx  context.Context
	root string
}

func (r packRepo) git(input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(r.ctx, packGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.root
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func workLocation(ctx context.Context, root, dir string, n *models.Node) string {
	r := packRepo{ctx, root}
	preferred := ""
	if l, err := lane.NewStore(dir).FindByItem(n.ID); err == nil {
		preferred = l.Item(n.ID).Branch
	}
	records := gitlink.ForItem(filepath.Dir(dir), n.ID)
	if preferred == "" && len(records) > 0 {
		preferred = records[len(records)-1].Name
	}
	hashes, guess := r.locationHashes(n, records)
	commit, sha := "unknown", ""
	if len(hashes) > 0 {
		out, err := r.git(strings.Join(hashes, "\n")+"\n", "log", "--no-walk=sorted", "-1", "--format=%H %s", "--stdin")
		if h, s, ok := strings.Cut(out, " "); err == nil && ok && len(h) >= 8 {
			sha = h
			commit = h[:8] + " " + s
			if guess {
				commit += " (guess from commit message)"
			}
		}
	}
	base := r.defaultRef()
	merged := "unknown"
	if sha != "" && base != "unknown" {
		if _, err := r.git("", "merge-base", "--is-ancestor", sha, base); err == nil {
			merged = "yes"
		} else if e, ok := err.(*exec.ExitError); ok && e.ExitCode() == 1 {
			merged = "no (not merged)"
		}
	}
	branch, tree := r.locationTree(sha, preferred)
	dirty := "Uncommitted files: unknown"
	if tree != "" && !guess {
		if out, err := (packRepo{ctx, tree}).git("", "status", "--porcelain=v1", "--no-renames", "-z", "-uall"); err == nil {
			dirty = locationFiles("Uncommitted files", out, 3)
		}
	}
	if branch == "" {
		branch = "unknown"
	}
	if tree == "" {
		tree = "unknown"
	}
	return fmt.Sprintf("## Where the work lives\n\n- Branch: %s\n- Worktree: %s\n- Commit: %s\n- Merged into %s: %s\n- %s\n- %s\n\n", branch, tree, commit, base, merged, r.changedFiles(hashes), dirty)
}

func (r packRepo) locationHashes(n *models.Node, records []gitlink.Branch) ([]string, bool) {
	var hashes []string
	for _, e := range n.Edges[string(RelCommittedIn)] {
		hashes = append(hashes, e.TargetID)
	}
	if len(hashes) > 0 {
		return hashes, false
	}
	for _, b := range records {
		if b.BaseSHA == "" {
			continue
		}
		out, err := r.git("", "rev-list", "--first-parent", "--no-merges", b.BaseSHA+"..refs/heads/"+b.Name)
		if err == nil {
			hashes = append(hashes, strings.Fields(out)...)
		}
	}
	if len(hashes) > 0 {
		return hashes, false
	}
	out, err := r.git("", "log", "--branches", "--fixed-strings", "--grep="+n.ID, "--format=%H%x00%s%x00%(trailers)%x00")
	if err != nil {
		return nil, false
	}
	fields := strings.Split(out, "\x00")
	for len(fields) >= 3 {
		if slices.Contains(parseTrailers(fields[1]+"\n"+fields[2]), n.ID) {
			hashes = append(hashes, strings.TrimSpace(fields[0]))
		}
		fields = fields[3:]
	}
	return hashes, true
}

func (r packRepo) defaultRef() string {
	if ref, err := r.git("", "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return ref
	}
	for _, ref := range []string{"main", "master"} {
		if _, err := r.git("", "show-ref", "--verify", "--quiet", "refs/heads/"+ref); err == nil {
			return ref
		}
	}
	return "unknown"
}

func (r packRepo) locationTree(sha, preferred string) (string, string) {
	out, _ := r.git("", "worktree", "list", "--porcelain", "-z")
	trees := map[string]string{}
	path := ""
	for _, field := range strings.Split(out, "\x00") {
		if p, ok := strings.CutPrefix(field, "worktree "); ok {
			path = p
		}
		if b, ok := strings.CutPrefix(field, "branch refs/heads/"); ok {
			trees[b] = path
		}
	}
	if sha == "" {
		return preferred, trees[preferred]
	}
	refs, err := r.git("", "for-each-ref", "--contains="+sha, "--format=%(refname:strip=2)", "refs/heads/")
	if err != nil || refs == "" {
		return "", ""
	}
	branches := strings.Split(refs, "\n")
	if slices.Contains(branches, preferred) {
		return preferred, trees[preferred]
	}
	if len(branches) > 1 {
		return "unknown (several branches hold this commit)\n- Branch guesses: " + strings.Join(branches, ", "), ""
	}
	return branches[0], trees[branches[0]]
}

func (r packRepo) changedFiles(hashes []string) string {
	if len(hashes) > 0 {
		out, err := r.git(strings.Join(hashes, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--no-commit-id", "--name-only", "-z")
		if err == nil {
			return locationFiles("Changed files", out, 0)
		}
	}
	return "Changed files: unknown"
}

func locationFiles(label, out string, skip int) string {
	var files []string
	for _, path := range strings.Split(out, "\x00") {
		if len(path) > skip {
			files = append(files, path[skip:])
		}
	}
	slices.Sort(files)
	files = slices.Compact(files)
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%d)", label, len(files))
	for _, path := range files[:min(20, len(files))] {
		fmt.Fprintf(&b, "\n  - %s", path)
	}
	return b.String()
}
