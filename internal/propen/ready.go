package propen

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// TreeOf fingerprints the reviewed files at the pull request's head on GitHub.
func TreeOf(ctx context.Context, r gitwatch.Runner, pr *gitwatch.OpenPR) (string, error) {
	tree, err := prready.ReviewTree(ctx, r, pr.HeadSHA)
	if err != nil {
		return "", fmt.Errorf("pull request #%d: %w\n  fix: git fetch origin %s",
			pr.Number, err, usage.ShellQuote(pr.Branch))
	}
	return tree, nil
}

// State says what GitHub has for a pull request now.
func State(ctx context.Context, r gitwatch.Runner, repo string, number int) string {
	// It is worth knowing also after Ctrl-C.
	pr, err := gitwatch.ReadOpenPR(context.WithoutCancel(ctx), r, repo, number)
	if err != nil {
		return fmt.Sprintf("the state of pull request #%d is not known: %v", number, err)
	}
	return describe(pr)
}

func describe(pr *gitwatch.OpenPR) string {
	state := "ready"
	if pr.Draft {
		state = "a draft"
	}
	return fmt.Sprintf("pull request #%d is %s (%s) at commit %s into %s", pr.Number, state, strings.ToLower(pr.State), pr.HeadSHA, pr.Base)
}

// MarkReady takes pr, as the caller read and checked it, out of draft.
//
// GitHub has no call that marks a pull request ready only at a given commit,
// so another push can arrive between the check and the mark. MarkReady reads
// the pull request again after its own mark, and sets it back to draft when
// the commit or base is another one. For that short time it was ready, and
// GitHub may have told reviewers so. A push after the second read is not seen.
//
// When the mark or the second read fails, or GitHub does not show it open and
// ready, MarkReady changes nothing more: a person can have changed it. The
// error says what GitHub has.
func MarkReady(ctx context.Context, r gitwatch.Runner, repo string, pr *gitwatch.OpenPR) error {
	number := strconv.Itoa(pr.Number)
	_, failed := gitwatch.GH(ctx, r, "pr", "ready", number, "--repo="+repo)
	ctx = context.WithoutCancel(ctx) // the state is worth knowing also after Ctrl-C
	now, err := gitwatch.ReadOpenPR(ctx, r, repo, pr.Number)
	if err != nil {
		return errors.Join(failed, fmt.Errorf("pull request #%d may be ready now, because it could not be read again: %w\n  see: gh pr view %s --repo %s",
			pr.Number, err, number, repo))
	}
	if failed == nil && (now.State != "OPEN" || now.Draft) {
		failed = errors.New("gh marked the pull request ready, and GitHub does not show it open and ready")
	}
	if failed != nil {
		return fmt.Errorf("%w\n%s, and wipnote changed nothing more", failed, describe(now))
	}
	if now.HeadSHA == pr.HeadSHA && now.Base == pr.Base {
		return nil
	}
	changed := fmt.Errorf("pull request #%d changed while it was marked ready: commit %s into %s became commit %s into %s, which has no review",
		pr.Number, pr.HeadSHA, pr.Base, now.HeadSHA, now.Base)
	if _, err := gitwatch.GH(ctx, r, "pr", "ready", number, "--undo", "--repo="+repo); err != nil {
		return errors.Join(changed, fmt.Errorf("it could not be set back to draft and may be ready now: %w\n  fix: gh pr ready %s --undo --repo %s", err, number, repo))
	}
	return fmt.Errorf("%w. It is set back to draft", changed)
}
