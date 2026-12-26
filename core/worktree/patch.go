package worktree

import (
	"bytes"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// Options that make git diff and git log print patches patch-id can compare,
// whatever the user's diff settings are. Both sides have one prefix, since -R
// swaps the two and a reversed patch must still match.
var patchOpts = []string{"-p", "-U3", "--no-ext-diff", "--no-textconv", "--no-renames",
	"--ignore-submodules=none", "--full-index", "--binary", "--src-prefix=x/", "--dst-prefix=x/"}

// patchMerged reports whether tip's changes reached defaultRef as patches:
// every commit picked one by one, or the whole branch squashed into one commit.
// It still finds them after later commits have changed the same lines. When git
// fails or the default branch undid a change, the answer is no.
func patchMerged(repoRoot, defaultRef, tip string) bool {
	base, err := git(repoRoot, "merge-base", defaultRef, tip)
	if err != nil {
		return false
	}
	only, since := defaultRef+".."+tip, tip+".."+defaultRef
	count, countErr := git(repoRoot, "rev-list", "--count", only)
	commits, commitsErr := commitPatchIDs(repoRoot, only)
	whole, wholeErr := patchIDs(repoRoot, append(append([]string{"diff"}, patchOpts...), base, tip))
	merged, mergedErr := commitPatchIDs(repoRoot, since)
	if countErr != nil || commitsErr != nil || wholeErr != nil || mergedErr != nil {
		return false
	}
	// A merge commit has no patch id, though it can carry changes of its own. A
	// branch with one therefore never counts as picked.
	picked := strconv.Itoa(len(commits)) == count && holdsAll(merged, commits)
	if !picked && !holdsAll(merged, whole) {
		return false
	}
	// A revert can undo one commit or the whole branch, however it was merged.
	undone, err := commitPatchIDs(repoRoot, since, "-R")
	return err == nil && !holdsAny(undone, slices.Concat(commits, whole)) &&
		stillChanged(repoRoot, base, defaultRef, tip)
}

// holdsAll reports whether have holds each id at least as often as want, which
// is not empty. Two commits can have one patch id, so one match is not enough.
func holdsAll(have, want []string) bool {
	left := map[string]int{}
	for _, id := range have {
		left[id]++
	}
	for _, id := range want {
		if left[id]--; left[id] < 0 {
			return false
		}
	}
	return len(want) > 0
}

func holdsAny(have, ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(have, id) })
}

// stillChanged reports whether every file tip changed since base differs from
// base in defaultRef too. A file back at base was reverted there, even when no
// single commit is the exact reverse of a patch.
func stillChanged(repoRoot, base, defaultRef, tip string) bool {
	changed := func(ref string) ([]string, error) {
		out, err := exec.Command("git", "-C", repoRoot, "diff", "--name-only", "-z", "--no-renames",
			"--no-ext-diff", "--ignore-submodules=none", base, ref).Output()
		return strings.Split(string(out), "\x00"), err
	}
	ours, oursErr := changed(tip)
	theirs, theirsErr := changed(defaultRef)
	return oursErr == nil && theirsErr == nil &&
		!slices.ContainsFunc(ours, func(file string) bool { return !slices.Contains(theirs, file) })
}

// commitPatchIDs returns the patch id of each commit in the range. Merge
// commits and commits without a change have none. The option -R gives the ids of
// the commits' reverts.
func commitPatchIDs(repoRoot, commits string, opts ...string) ([]string, error) {
	return patchIDs(repoRoot, slices.Concat([]string{"log", "--no-merges", "--format=commit %H"},
		patchOpts, opts, []string{commits}))
}

// patchIDs runs a git command that prints patches and returns their ids.
// --verbatim keeps whitespace, which can change what the code does. Git before
// 2.39 lacks it and fails, so there no branch counts as merged by patch.
func patchIDs(repoRoot string, args []string) ([]string, error) {
	patches, err := exec.Command("git", append([]string{"-C", repoRoot}, args...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	cmd := exec.Command("git", "-C", repoRoot, "patch-id", "--verbatim")
	cmd.Stdin = bytes.NewReader(patches)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git patch-id: %w", err)
	}
	var ids []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if id, _, ok := strings.Cut(line, " "); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
