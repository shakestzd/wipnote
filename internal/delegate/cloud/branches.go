package cloud

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func defaultHead(ctx context.Context, dir string) (string, string, error) {
	out, err := git(ctx, dir, "ls-remote", "--symref", "origin", "HEAD")
	if err != nil {
		return "", "", err
	}
	var name, sha string
	for _, line := range strings.Split(out, "\n") {
		value, ref, _ := strings.Cut(line, "\t")
		if ref != "HEAD" {
			continue
		}
		if branch, ok := strings.CutPrefix(value, "ref: refs/heads/"); ok {
			name = branch
		} else {
			sha = value
		}
	}
	if name == "" || sha == "" {
		return "", "", fmt.Errorf("cloud: cannot identify the default branch on origin")
	}
	return name, sha, nil
}

// checkDefault reports every intervening commit without assuming which actor
// pushed it, and a branch that no longer holds the commit it had at the start.
func (o *Collection) checkDefault(ctx context.Context, dir string, heads map[string]string, s Session) error {
	if s.DefaultBranch == "" {
		return nil
	}
	head := heads[s.DefaultBranch]
	if head == "" {
		return fmt.Errorf("cloud: default branch %s disappeared", s.DefaultBranch)
	}
	if head == s.DefaultCommit {
		return nil
	}
	known := hasCommit(ctx, dir, s.DefaultCommit)
	kept := false
	if known {
		var err error
		if kept, err = gitSays(ctx, dir, 1, "merge-base", "--is-ancestor", s.DefaultCommit, head); err != nil {
			return err
		}
	}
	if !kept {
		o.Strays = append(o.Strays, fmt.Sprintf("%s rewound from %s to %s", s.DefaultBranch, s.DefaultCommit, head))
	}
	if !known { // a fetch of every branch did not bring it, so no branch holds it
		return nil
	}
	log, err := git(ctx, dir, "rev-list", s.DefaultCommit+".."+head)
	if err != nil {
		return err
	}
	for _, sha := range strings.Fields(log) {
		o.Strays = append(o.Strays, s.DefaultBranch+" "+sha)
	}
	return nil
}

func hasCommit(ctx context.Context, dir, sha string) bool {
	_, err := git(ctx, dir, "cat-file", "-e", sha+"^{commit}")
	return err == nil
}

func reportBranch(id string, turn int) string {
	branch := WorkBranch(id) + "-result"
	if turn > 1 {
		branch += "-" + strconv.Itoa(turn)
	}
	return branch
}
func isReport(branch, id string, turn int) bool {
	for i := 1; i <= turn; i++ {
		if branch == reportBranch(id, i) {
			return true
		}
	}
	return false
}
func reportInstruction(id string, turn int) string {
	return "\nFinally commit your public summary as result.md on a separate branch " + reportBranch(id, turn) + " and push that branch. Include no private data."
}

// ReportReady checks only the advertised ref. Only result fetches the report.
func ReportReady(ctx context.Context, store *runstore.Store, id string, s Session) (bool, error) {
	return gitSays(ctx, projectOf(store.Root()), 2, "ls-remote", "--exit-code", "origin", "refs/heads/"+reportBranch(id, s.ReportTurn))
}
