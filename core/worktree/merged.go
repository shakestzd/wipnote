package worktree

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Merged states reported for a worktree's branch.
const (
	MergedAncestor = "merged"
	MergedSquash   = "merged (squash)"
	MergedNot      = "not merged"
	MergedNoBranch = "no branch"
)

// Entry is one worktree of the repo with the facts list and clean act on.
type Entry struct {
	Path       string `json:"path"`
	RelPath    string `json:"rel_path"`
	Branch     string `json:"branch"`
	Head       string `json:"head"`
	Main       bool   `json:"main"`
	Current    bool   `json:"current"`
	Locked     bool   `json:"locked"`
	LockReason string `json:"lock_reason,omitempty"`
	Tracked    bool   `json:"tracked_changes"`
	Untracked  bool   `json:"untracked_files"`
	Merged     string `json:"merged"`
	WorkItem   string `json:"work_item,omitempty"`
	Removable  bool   `json:"removable"`
	keep       string // why a merged branch must stay anyway (protectReason)
	held       string // why a worker or a work item still needs it (Guards)
	hidden     bool   // Tracked only because of edits git status leaves out
	Reason     string `json:"reason"`
	Action     string `json:"action,omitempty"`
	Archive    string `json:"archive,omitempty"` // where its ignored files went
	// RemovableUnknown is set when the guards could not be read, so
	// Removable and Reason say nothing.
	RemovableUnknown bool `json:"removable_unknown,omitempty"`
}

// prLookup reports a PR for branch, merged into the default branch, whose head
// equals tip. An error means the question could not be asked, not that there is no such PR.
type prLookup func(repoRoot, branch, tip string) (int, bool, error)

// ghMergedPR is the lookup in use. A var so tests can stand in for the network.
var ghMergedPR prLookup = defaultGhMergedPR

var workItemRe = regexp.MustCompile(`\b(?:feat|bug|spk|trk)-[0-9a-f]{8}\b`)

// DefaultRef finds the ref merged work is measured against: origin's HEAD,
// else origin/main, origin/master, main, master.
func DefaultRef(repoRoot string) string {
	if out, err := git(repoRoot, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && out != "" {
		return out
	}
	for _, ref := range []string{"origin/main", "origin/master", "main", "master"} {
		if _, err := git(repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// MergedState says how tip is merged into defaultRef, by the first rule that
// matches: ancestry, a merge-tree equal to the default tree (squash), then a
// GitHub PR merged into the default branch whose head equals tip.
func MergedState(repoRoot, defaultRef, branch, tip string) string {
	state, _ := mergedState(repoRoot, defaultRef, branch, tip)
	return state
}

// mergedState is MergedState with the reason the PR lookup could not be made.
func mergedState(repoRoot, defaultRef, branch, tip string) (string, error) {
	if defaultRef != "" {
		if _, err := git(repoRoot, "merge-base", "--is-ancestor", tip, defaultRef); err == nil {
			return MergedAncestor, nil
		}
		if squashMerged(repoRoot, defaultRef, tip) {
			return MergedSquash, nil
		}
	}
	n, ok, err := ghMergedPR(repoRoot, branch, tip)
	if ok {
		return fmt.Sprintf("merged (PR #%d)", n), nil
	}
	return MergedNot, err
}

func squashMerged(repoRoot, defaultRef, tip string) bool {
	out, err := exec.Command("git", "-C", repoRoot, "merge-tree", "--write-tree", defaultRef, tip).Output()
	if err != nil {
		return false
	}
	tree, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	want, err := git(repoRoot, "rev-parse", defaultRef+"^{tree}")
	return err == nil && tree != "" && tree == want
}

// ghTimeout bounds one GitHub lookup.
const ghTimeout = 30 * time.Second

// ghIn is a gh command about the repository at repoRoot. GH_REPO would point it at
// another one, whose answer says nothing about the branches here.
func ghIn(ctx context.Context, repoRoot string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = repoRoot
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GH_REPO=") })
	return cmd
}

func defaultGhMergedPR(repoRoot, branch, tip string) (int, bool, error) {
	if on, err := githubRemote(repoRoot); err != nil || !on {
		return 0, false, err // no GitHub remote, so no pull request
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return 0, false, err
	}
	// A stalled lookup fails, and a failed lookup keeps the branch.
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := ghIn(ctx, repoRoot, "pr", "list", "--head", branch, "--state", "merged",
		"--json", "number,headRefOid,baseRefName")
	out, err := cmd.Output()
	if err != nil {
		return 0, false, fmt.Errorf("gh pr list: %w", err)
	}
	var prs []struct {
		Number      int    `json:"number"`
		HeadRefOid  string `json:"headRefOid"`
		BaseRefName string `json:"baseRefName"`
	}
	if err := json.Unmarshal(out, &prs); err != nil {
		return 0, false, fmt.Errorf("gh pr list: %w", err)
	}
	// A PR merged into a release branch leaves its changes out of the default one.
	base := branchOf(DefaultRef(repoRoot))
	for _, pr := range prs {
		if pr.HeadRefOid == tip && pr.BaseRefName == base {
			return pr.Number, true, nil
		}
	}
	return 0, false, nil
}

// githubRemote reports whether any remote is on GitHub, whatever its name, so
// the repo can have pull requests. A failure is no answer.
func githubRemote(repoRoot string) (bool, error) {
	remotes, err := git(repoRoot, "remote", "-v")
	if err != nil {
		return false, fmt.Errorf("git remote: %w: %s", err, firstLine(remotes))
	}
	return strings.Contains(remotes, "github.com"), nil
}

// branchOf is the branch name in a default ref: "main" for "origin/main".
func branchOf(defaultRef string) string {
	if _, name, ok := strings.Cut(defaultRef, "/"); ok {
		return name
	}
	return defaultRef
}

// ListWorktrees returns every worktree of the repo; cwd marks the current one.
func ListWorktrees(repoRoot, cwd string, guards Guards) ([]Entry, error) {
	out, err := git(repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w: %s", err, out)
	}
	entries := parseWorktreeList(out)
	defaultRef := DefaultRef(repoRoot)
	current := realPath(cwd)
	if top, err := git(cwd, "rev-parse", "--show-toplevel"); err == nil {
		current = realPath(top)
	}
	linked := linkedPaths(entries)
	for i := range entries {
		e := &entries[i]
		e.Main = i == 0
		e.Current = realPath(e.Path) == current
		e.RelPath = relTo(repoRoot, e.Path)
		e.WorkItem = guards.workItem(e)
		e.held = guards.held(e)
		inspectEntry(repoRoot, defaultRef, e)
		if e.Removable {
			if why := ignoredReason(e.Path, guards.StoreDir, linked); why != "" {
				e.Removable, e.Reason = false, why
			}
		}
	}
	return entries, nil
}

func inspectEntry(repoRoot, defaultRef string, e *Entry) {
	var prErr error
	if e.Branch == "" {
		e.Merged = MergedNoBranch
	} else {
		e.Merged, prErr = mergedState(repoRoot, defaultRef, e.Branch, e.Head)
		e.keep = protectReason(repoRoot, defaultRef, e)
	}
	if _, err := os.Stat(e.Path); err != nil {
		e.Reason = "directory missing (run git worktree prune)"
		return
	}
	work, err := UncommittedWork(e.Path)
	if err != nil {
		e.Reason = "cannot check for uncommitted work: " + firstLine(err.Error())
		return
	}
	e.Tracked, e.Untracked, e.hidden = work.Tracked, work.Untracked, work.Hidden
	e.Reason = keepReason(e)
	e.Removable = e.Reason == ""
	if prErr != nil && e.Reason == MergedNot {
		e.Reason += " (" + prFailed(prErr) + ")"
	}
	if e.Removable {
		e.Reason = "clean, " + e.Merged
	}
}

func keepReason(e *Entry) string {
	switch {
	case e.Main:
		return "main checkout"
	case e.Current:
		return "current worktree"
	case e.held != "":
		return e.held
	case e.Locked:
		return "locked"
	case e.hidden:
		return "edits hidden by assume-unchanged or skip-worktree"
	case e.Tracked:
		return "tracked changes"
	case e.Untracked:
		return "untracked files"
	case e.keep != "":
		return e.keep
	case e.Branch == "":
		return "no branch (detached HEAD)"
	case e.Merged == MergedNot:
		return "not merged"
	}
	return ""
}

// protectReason keeps branches that count as merged but must never be
// removed: the default branch itself (a release worktree on main is an
// ancestor of origin/main, and clean would delete main), and a branch with no
// commits of its own, which is a just-created worktree whose worker has not
// committed yet rather than finished work.
func protectReason(repoRoot, defaultRef string, e *Entry) string {
	if e.Branch == branchOf(defaultRef) || e.Branch == "main" || e.Branch == "master" {
		return "default branch"
	}
	if defaultRef == "" {
		return ""
	}
	if tip, err := git(repoRoot, "rev-parse", defaultRef+"^{commit}"); err == nil && tip == e.Head {
		return "no commits yet"
	}
	return ""
}

// CleanWorktrees lists worktrees and, when apply is set, removes each
// removable one, then prunes. A branch is deleted only when its commits are
// merged by ancestry, pushed, or the head of a merged PR. Never forces, never
// touches remotes. load reads the guards: once for the list, and again before
// each removal, so work that starts meanwhile is kept.
func CleanWorktrees(repoRoot, cwd string, apply bool, load func() (Guards, error)) ([]Entry, error) {
	guards, err := load()
	if err != nil {
		return nil, err
	}
	entries, err := ListWorktrees(repoRoot, cwd, guards)
	if err != nil {
		return nil, err
	}
	if !apply {
		return entries, nil
	}
	r := remover{repoRoot: repoRoot, defaultRef: DefaultRef(repoRoot), store: guards.StoreDir,
		linked: linkedPaths(entries), load: load}
	for i := range entries {
		if entries[i].Removable {
			r.remove(&entries[i])
		}
	}
	_, _ = git(repoRoot, "worktree", "prune")
	return entries, nil
}

// linkedPaths is every worktree but the main checkout, which git lists first.
func linkedPaths(entries []Entry) []string {
	var linked []string
	for _, e := range entries[min(1, len(entries)):] {
		linked = append(linked, e.Path)
	}
	return linked
}

func parseWorktreeList(out string) []Entry {
	var entries []Entry
	for block := range strings.SplitSeq(strings.TrimSpace(out), "\n\n") {
		var e Entry
		for line := range strings.SplitSeq(block, "\n") {
			key, val, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				e.Path = val
			case "HEAD":
				e.Head = val
			case "branch":
				e.Branch = strings.TrimPrefix(val, "refs/heads/")
			case "locked":
				e.Locked, e.LockReason = true, val
			}
		}
		if e.Path != "" {
			entries = append(entries, e)
		}
	}
	return entries
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func relTo(root, p string) string {
	rel, err := filepath.Rel(realPath(root), realPath(p))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p
	}
	return rel
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
