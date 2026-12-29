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
		Fix: rebaseCommand(in.Branch) + "  # fold commits of one scope together", hits: slices.Repeat(about(""), n),
		// With this one published, only a rewrite of published commits helps.
		Touches: []string{in.Branch.Commits[max(in.MaxCommits, 1)-1].SHA}}}
}

// fixCommits finds commits that belong inside an earlier commit of the branch.
func fixCommits(in Input) []Finding {
	b := in.Branch
	var out []Finding
	firstWith := map[string]string{} // subject to commit
	subjects := map[string]string{}
	for _, c := range b.Commits {
		subject := c.Subject()
		subjects[c.SHA] = subject
		if target, ok := SquashTarget(subject); ok {
			f := Finding{Reason: fmt.Sprintf("%s is not squashed: %q", b.name(c.SHA), subject),
				Fix: autosquashCommand(b), hits: about(subject), Touches: []string{c.SHA}}
			if first := firstWith[target]; first != "" {
				f.Touches = append(f.Touches, first)
			}
			out = append(out, f)
			continue
		}
		if first, ok := firstWith[subject]; ok {
			out = append(out, Finding{Reason: fmt.Sprintf("commits %s and %s have the same subject: %q", b.inList(first), b.inList(c.SHA), subject),
				Fix: foldCommand(b, first, c.SHA), hits: about(subject), Touches: []string{first, c.SHA}})
		} else {
			firstWith[subject] = c.SHA
		}
		for _, rw := range c.Rewrites {
			if b.LogEvery && isChangelog(rw.Path) {
				continue
			}
			out = append(out, Finding{Reason: fmt.Sprintf("%s fixes code that %s added in %s", b.name(c.SHA), short(rw.SHA), rw.Path),
				Fix: foldCommand(b, rw.SHA, c.SHA), Touches: []string{rw.SHA, c.SHA},
				hits: about(strings.Join([]string{rw.Path, subjects[rw.SHA], subject}, "\n"))})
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

// filesChangedTwice leaves out the changelog of a repository that wants an
// entry in every commit.
func filesChangedTwice(in Input) []Finding {
	b := in.Branch
	by := map[string][]string{}
	var order []string
	for _, c := range b.Commits {
		for _, f := range c.changed() {
			if b.LogEvery && isChangelog(f.Path) {
				continue
			}
			if by[f.Path] == nil {
				order = append(order, f.Path)
			}
			by[f.Path] = append(by[f.Path], c.SHA)
		}
	}
	var out []Finding
	for _, path := range order {
		if shas := by[path]; len(shas) > 1 {
			names := make([]string, len(shas))
			for i, sha := range shas {
				names[i] = b.inList(sha)
			}
			out = append(out, Finding{Reason: fmt.Sprintf("%s is changed by %d commits: %s", path, len(shas), strings.Join(names, ", ")),
				Fix: foldCommand(b, shas[0], shas[len(shas)-1]), hits: slices.Repeat(about(path), len(shas)), Touches: shas})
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
			quotedBase(in.Branch), short(s.Last), s.Name, RuleStacked), hits: about(s.Shared...)}}
}

// rebaseCommand opens the branch's commits for a change. It keeps merges.
func rebaseCommand(b Branch) string {
	if slices.ContainsFunc(b.Commits, func(c Commit) bool { return c.Merge }) {
		return "git rebase -i --rebase-merges " + quotedBase(b)
	}
	return "git rebase -i " + quotedBase(b)
}

func quotedBase(b Branch) string { return usage.ShellQuote(b.Base) }

func autosquashCommand(b Branch) string {
	return "GIT_SEQUENCE_EDITOR=: " + rebaseCommand(b) + " --autosquash"
}

func rewordCommand(b Branch, sha string) string {
	if sha == b.Staged {
		return "commit again with another message"
	}
	return fmt.Sprintf("%s  # mark %s reword", rebaseCommand(b), short(sha))
}

func foldCommand(b Branch, into, from string) string {
	if from == b.Staged {
		return fmt.Sprintf("git commit --fixup=%s && %s", short(into), autosquashCommand(b))
	}
	return fmt.Sprintf("%s  # move %s below %s and mark it fixup", rebaseCommand(b), short(from), short(into))
}

// lastToChange is the last commit of the branch that changed the file, or none.
func lastToChange(b Branch, path string) []string {
	for _, c := range slices.Backward(b.Commits) {
		if slices.ContainsFunc(c.changed(), func(f filePatch) bool { return f.Path == path }) {
			return []string{c.SHA}
		}
	}
	return nil
}

// amendFile is the command that folds an edit of path into the last commit
// of the branch that changed it.
func amendFile(b Branch, path string) string {
	last := lastToChange(b, path)
	switch {
	case last == nil: // a merge brought the line in
		return "git commit -- " + usage.ShellQuote(path)
	case last[0] == b.Staged:
		return "stage it and commit again"
	}
	return fmt.Sprintf("git commit --fixup=%s -- %s && %s", short(last[0]), usage.ShellQuote(path), autosquashCommand(b))
}
