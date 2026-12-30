package prready

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
)

// autosquash are the subject prefixes that git rebase --autosquash folds.
var autosquash = []string{"fixup! ", "squash! ", "amend! "}

func tooManyCommits(in Input) []Finding {
	n := len(in.Branch.Commits)
	if n <= in.MaxCommits {
		return nil
	}
	return []Finding{{Reason: fmt.Sprintf("the branch has %d commits, and the limit is %d", n, in.MaxCommits),
		Fix: rebaseCommand(in.Branch) + "  # fold commits of one scope together", hits: slices.Repeat(about(""), n)}}
}

// fixCommits finds commits that belong inside an earlier commit of the branch.
func fixCommits(in Input) []Finding {
	var out []Finding
	firstWith := map[string]string{} // subject to commit
	subjects := map[string]string{}
	for _, c := range in.Branch.Commits {
		subject := c.Subject()
		subjects[c.SHA] = subject
		if _, ok := SquashTarget(subject); ok {
			out = append(out, Finding{Reason: fmt.Sprintf("commit %s is not squashed: %q", short(c.SHA), subject),
				Fix: autosquashCommand(in.Branch), hits: about(subject)})
			continue
		}
		if first, ok := firstWith[subject]; ok {
			out = append(out, Finding{Reason: fmt.Sprintf("commits %s and %s have the same subject: %q", short(first), short(c.SHA), subject),
				Fix: foldCommand(in.Branch, first, c.SHA), hits: about(subject)})
		} else {
			firstWith[subject] = c.SHA
		}
		for _, rw := range c.Rewrites {
			out = append(out, Finding{Reason: fmt.Sprintf("commit %s fixes code that %s added in %s", short(c.SHA), short(rw.SHA), rw.Path),
				Fix: foldCommand(in.Branch, rw.SHA, c.SHA), hits: about(strings.Join([]string{rw.Path, subjects[rw.SHA], subject}, "\n"))})
		}
	}
	return out
}

// SquashTarget is the subject of the commit that a fixup!, squash! or amend!
// commit belongs in.
func SquashTarget(subject string) (target string, ok bool) {
	for target = subject; ; ok = true { // one can be made for another
		i := slices.IndexFunc(autosquash, func(p string) bool { return strings.HasPrefix(target, p) })
		if i < 0 {
			return target, ok
		}
		target = strings.TrimPrefix(target, autosquash[i])
	}
}

func filesChangedTwice(in Input) []Finding {
	by := map[string][]string{}
	var order []string
	for _, c := range in.Branch.Commits {
		for _, f := range c.changed() {
			if by[f.Path] == nil {
				order = append(order, f.Path)
			}
			by[f.Path] = append(by[f.Path], short(c.SHA))
		}
	}
	var out []Finding
	for _, path := range order {
		if shas := by[path]; len(shas) > 1 {
			out = append(out, Finding{Reason: fmt.Sprintf("%s is changed by %d commits: %s", path, len(shas), strings.Join(shas, ", ")),
				Fix: foldCommand(in.Branch, shas[0], shas[len(shas)-1]), hits: slices.Repeat(about(path), len(shas))})
		}
	}
	return out
}

// sharesAnotherBranch names the shared commits and prints no command that
// drops them: a backup or a worker's branch, cut from this one, looks the same
// in git as the branch that this one was cut from.
func sharesAnotherBranch(in Input) []Finding {
	s := in.Branch.Stacked
	if s == nil {
		return nil
	}
	return []Finding{{Reason: fmt.Sprintf("the branch shares %d commits with %s that %s does not have: %s",
		len(s.Shared), s.Name, in.Branch.Base, strings.Join(s.Shared, "; ")),
		Fix: fmt.Sprintf("decide whose they are: git log --stat %s..%s\n"+
			"         If they are the work of %s, wait until it merges or take them out of this branch.\n"+
			"         If they belong here, pass --override '%s=<reason>'.",
			usage.ShellQuote(in.Branch.Base), short(s.Last), s.Name, RuleStacked), hits: about(s.Shared...)}}
}

// rebaseCommand opens the branch's commits for a change. It keeps merges.
func rebaseCommand(b Branch) string {
	if slices.ContainsFunc(b.Commits, func(c Commit) bool { return c.Merge }) {
		return "git rebase -i --rebase-merges " + usage.ShellQuote(b.Base)
	}
	return "git rebase -i " + usage.ShellQuote(b.Base)
}

func autosquashCommand(b Branch) string {
	return "GIT_SEQUENCE_EDITOR=: " + rebaseCommand(b) + " --autosquash"
}

func foldCommand(b Branch, into, from string) string {
	return fmt.Sprintf("%s  # move %s below %s and mark it fixup", rebaseCommand(b), short(from), short(into))
}

// amendFile is the command that folds an edit of path into the last commit
// of the branch that changed it.
func amendFile(b Branch, path string) string {
	for _, c := range slices.Backward(b.Commits) {
		if slices.ContainsFunc(c.changed(), func(f filePatch) bool { return f.Path == path }) {
			return fmt.Sprintf("git commit --fixup=%s -- %s && %s", short(c.SHA), usage.ShellQuote(path), autosquashCommand(b))
		}
	}
	return "git commit -- " + usage.ShellQuote(path) // a merge brought the line in
}
