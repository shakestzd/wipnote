package prready

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// maxShared is how many shared commits a finding or a notice names.
const maxShared = 5

// OpenPulls is what GitHub said about the open pull requests of the repository.
// The zero value means that nobody asked.
type OpenPulls struct {
	List []gitwatch.OpenPR
	Err  error
}

// sharesAnotherBranch refuses commits that another open pull request brings.
// Any other shared commits are a notice: a backup, a worker's branch, or an
// upper branch on an older version of this one looks the same in git as the
// branch that this one was cut from. So a printed command drops only commits
// that GitHub says are merged.
func sharesAnotherBranch(in Input) []Finding {
	b := in.Branch
	out := mergedAlready(b)
	seen := map[string]bool{}
	for _, s := range b.Stacked {
		pull := in.OpenPulls.with(s, b)
		if pull == nil {
			continue
		}
		seen[s.Name] = true
		out = append(out, Finding{Reason: fmt.Sprintf("%s, and its open pull request #%d brings them: %s", s.describe(b), pull.Number, s.commits()),
			Fix: fmt.Sprintf("pass --base %s to put this pull request on top of #%d, wait until that one merges, or take the commits out of this branch.\n"+
				"         To see them: git log --stat %s..%s", usage.ShellQuote(s.Name), pull.Number, usage.ShellQuote(b.Base), short(s.Last)),
			hits: about(s.Shared...)})
	}
	for _, s := range b.Stacked {
		if seen[s.Name] {
			continue
		}
		seen[s.Name] = true
		reason := s.describe(b) + ": " + s.commits()
		if in.OpenPulls.Err != nil {
			reason += fmt.Sprintf(". Not checked whether they are in an open pull request: %v", in.OpenPulls.Err)
		}
		out = append(out, Finding{Reason: reason, hits: about(s.Shared...), notice: true})
	}
	return out
}

// with is the open pull request of s that brings the commits that s shares with
// b, or nil. Its head must be the commit that this clone has. A pull request
// into b, or into a branch that has the commits too, does not bring them.
func (p OpenPulls) with(s Stacked, b Branch) *gitwatch.OpenPR {
	for i, pr := range p.List {
		if pr.Fork || pr.Branch != s.Name || pr.HeadSHA != s.Head || s.Name == b.BaseName || pr.Base == b.Name ||
			slices.ContainsFunc(b.Stacked, func(o Stacked) bool { return o.Name == pr.Base }) {
			continue
		}
		return &p.List[i]
	}
	return nil
}

func (s Stacked) describe(b Branch) string {
	return fmt.Sprintf("the branch shares %d commits with %s that %s does not have", len(s.Shared), s.Name, b.Base)
}

func (s Stacked) commits() string {
	shown := strings.Join(s.Shared[:min(len(s.Shared), maxShared)], "; ")
	if more := len(s.Shared) - maxShared; more > 0 {
		shown += fmt.Sprintf(" and %d more", more)
	}
	return shown
}
