package gitlink

import (
	"slices"
	"strings"
)

// maxScan bounds how many default-branch commits one landing check compares.
const maxScan = "500"

// Commits reads from git what the branch's work is: own, the commits made on
// it, and landed, the commits a rebase or squash merge made of them on the
// default branch. updated is b with its Tip and Landed fields as git has them
// now. Landed means all of the work is on every default branch this clone has.
//
// own is empty when the branch was fast-forwarded into the default branch:
// git then keeps no line between the two, and the links written at commit time
// are the record.
func Commits(repoRoot string, b Branch) (own, landed []string, updated Branch) {
	tip := tipOf(repoRoot, b)
	if tip == "" || b.BaseSHA == "" {
		return nil, nil, b
	}
	b.Tip, b.Landed = tip, false
	defaults := defaultRefs(repoRoot, b.Name)
	args := []string{"rev-list", "--first-parent", "^" + b.BaseSHA}
	onDefault := map[string]bool{}
	if len(defaults) > 0 {
		out, _ := git(repoRoot, append(args, defaults...)...)
		for _, sha := range strings.Fields(out) {
			onDefault[sha] = true
		}
	}
	// First parents only, so a merge of the default branch into this one does
	// not count other people's commits as this item's.
	out, err := git(repoRoot, append(args, "--no-merges", tip)...)
	if err != nil {
		return nil, nil, b
	}
	for _, sha := range strings.Fields(out) {
		if !onDefault[sha] {
			own = append(own, sha)
		}
	}
	if len(own) == 0 {
		return nil, nil, b
	}
	// A fork's default branch can take the work before the one that counts, so
	// the search goes on until every default branch has it.
	b.Landed = len(defaults) > 0
	for _, ref := range defaults {
		if _, err := git(repoRoot, "merge-base", "--is-ancestor", tip, ref); err == nil {
			continue // a true merge keeps the commits themselves
		}
		found, all := landedOn(repoRoot, ref, tip, own)
		// The replaced commits stay linked while a branch holds them, so the
		// work is not over until the branch is gone.
		b.Landed = b.Landed && all && Unreachable(repoRoot, tip)
		for _, sha := range found {
			if !slices.Contains(landed, sha) {
				landed = append(landed, sha)
			}
		}
	}
	return own, landed, b
}

// Settled reports that b's work landed and its branch did not move since.
func Settled(repoRoot string, b Branch) bool {
	return b.Landed && tipOf(repoRoot, b) == b.Tip
}

// landedOn finds the commits on ref that hold the change of the whole branch
// (a squash merge) or of one of own by the same author at the same time (a
// rebase merge or a cherry-pick). all reports that nothing of the branch is
// missing. git patch-id gives equal changes equal ids wherever they sit.
func landedOn(repoRoot, ref, tip string, own []string) (landed []string, all bool) {
	fork, err := git(repoRoot, "merge-base", ref, tip)
	if err != nil {
		return nil, false
	}
	files, _ := git(repoRoot, "diff", "--name-only", "--no-renames", "-z", fork, tip)
	if files == "" {
		return nil, false
	}
	args := []string{"--literal-pathspecs", "log", "--no-merges", "--max-count=" + maxScan, "--format=%H", fork + ".." + ref, "--"}
	out, err := git(repoRoot, append(args, strings.Split(strings.Trim(files, "\x00"), "\x00")...)...)
	if err != nil || out == "" {
		return nil, false
	}
	theirs := patchIDs(repoRoot, out, "--stdin", "--root")
	for whole := range patchIDs(repoRoot, "", fork, tip) {
		if sha := theirs[whole]; sha != "" {
			return []string{sha}, true
		}
	}
	mine := patchIDs(repoRoot, strings.Join(own, "\n"), "--stdin", "--root")
	for id, sha := range mine {
		if got := theirs[id]; got != "" && Stamp(repoRoot, got) == Stamp(repoRoot, sha) {
			landed = append(landed, got)
		}
	}
	return landed, len(landed) > 0 && len(landed) == len(mine)
}

// Stamp is a commit's author and author time, which a rebase, an amend and a
// cherry-pick all keep. "" when the clone does not hold the commit.
func Stamp(repoRoot, sha string) string {
	out, _ := git(repoRoot, "show", "-s", "--format=%an%x09%ae%x09%at", sha+"^{commit}")
	return out
}

// patchIDs maps the patch id of each patch `git diff-tree` prints for stdin and
// args to its commit.
func patchIDs(repoRoot, stdin string, args ...string) map[string]string {
	ids := map[string]string{}
	patch, err := gitIn(repoRoot, stdin+"\n", append([]string{"diff-tree", "-p", "--no-renames"}, args...)...)
	if err != nil {
		return ids
	}
	out, _ := gitIn(repoRoot, patch+"\n", "patch-id", "--stable")
	for f := strings.Fields(out); len(f) > 1; f = f[2:] {
		ids[f[0]] = f[1]
	}
	return ids
}

// Unreachable reports a commit this clone still holds that no branch or tag
// leads to: an amended, rebased or squashed one. A commit the clone does not
// hold may simply not be fetched, so it does not count.
func Unreachable(repoRoot, sha string) bool {
	if !holds(repoRoot, sha) {
		return false
	}
	out, err := git(repoRoot, "for-each-ref", "--contains", sha, "--count=1", "--format=%(refname)")
	return err == nil && out == ""
}
