package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/propen"
	"github.com/shakestzd/wipnote/internal/prready"
)

// prCallTimeout bounds one git or gh call. A push runs the project's
// pre-push hook, which can run its tests.
const prCallTimeout = 10 * time.Minute

type prOpenFlags struct {
	title, bodyFile, base, reviewer, item string
	overrides                             []string
	check                                 bool
}

func prOpenCmd() *cobra.Command {
	var f prOpenFlags
	cmd := &cobra.Command{
		Use:   "open --title T --body-file F",
		Short: "Check the branch, open a draft pull request and get a critical review of it",
		Long: "Checks the current branch and everything that a push of it publishes, pushes it, opens a\n" +
			"draft pull request (or updates the open one for the same base) and runs the principal\n" +
			"review in a new session, by another harness than the author's. It prints the report and\n" +
			"stops at the draft. When the verdict is merge with no blocking finding, a person decides,\n" +
			"and wipnote pr ready marks the pull request ready. Any other verdict fails the command:\n" +
			"fold each fix into its commit and run it again.\n\n" +
			"The first line names the work item that owns the branch. The reviewer gets its text as the\n" +
			"ticket, so pass --item <id> when it is the wrong one. A branch that no item owns goes to\n" +
			"your active item. The item keeps the verdict for the exact files that were read.\n" +
			"A fold that changes no file needs no new review. A changed file, or a rebase onto a base\n" +
			"that changed, does. A pull request that is ready is never turned back into a draft.\n\n" +
			"Rules: " + prready.RuleNames() + ".\n" +
			"The \"pr\" object of the wipnote config sets maxCommits and turns rules off:\n" +
			`{"pr": {"maxCommits": 10, "off": ["file-twice"]}}` + "\n" +
			"--override passes one rule once. Its reason is shown in the description.\n\n" +
			"home-path refuses only the home folder of the user who runs the command, and credential\n" +
			"only a token in a known format or a private key with a body. Any other match is a notice,\n" +
			"such as a home folder of somebody else, text after a word like password, or a token in a\n" +
			"test file. stacked-branch refuses commits that the open pull request of another branch\n" +
			"brings, unless --base names that branch. Any other branch with the same commits, such as\n" +
			"a backup, is a notice. A notice fails nothing, and the reviewer gets the notices to judge.\n\n" +
			"When a branch with findings starts with the commits of a merged pull request, one finding\n" +
			"stands for all of them and names the rebase that drops them. wipnote asks GitHub for that.",
		Args: cobra.NoArgs,
		RunE: prRun(func(ctx context.Context, out io.Writer) error { return runPROpen(ctx, out, f) }),
	}
	fl := cmd.Flags()
	fl.StringVar(&f.title, "title", "", "title of the pull request")
	fl.StringVar(&f.bodyFile, "body-file", "", "file with the description")
	fl.StringVar(&f.base, "base", "main", "branch the pull request merges into")
	fl.StringVar(&f.reviewer, "reviewer", "", "codex, claude or agy (default: another harness than the author's)")
	fl.StringArrayVar(&f.overrides, "override", nil, "pass a rule: <rule>=<reason>")
	fl.StringVar(&f.item, "item", "", "work item to record the branch under, also when another one is recorded")
	fl.BoolVar(&f.check, "check", false, "only run the checks")
	cmd.MarkFlagsMutuallyExclusive("check", "item") // --check records nothing
	_ = cmd.MarkFlagRequired("title")
	_ = cmd.MarkFlagRequired("body-file")
	return cmd
}

// prOpen is one run of the command.
type prOpen struct {
	out         io.Writer
	r           gitwatch.Runner
	top         string // the checkout's top folder
	owner       string // the store's owner; "" when --check finds no store
	branch      prready.Branch
	title, body string
	notices     []string // what the checks are not sure of, for the reviewer
}

func runPROpen(ctx context.Context, out io.Writer, f prOpenFlags) error {
	p, err := checkBranch(ctx, out, f)
	if err != nil || f.check {
		return err
	}
	// Whatever can stop the run is asked before anything is public.
	reviewers, err := propen.Reviewers(agent.DetectEnvHarness(), f.reviewer, exec.LookPath)
	if err != nil {
		return err
	}
	if err := prready.Unchanged(ctx, p.r, p.branch.Head); err != nil {
		return err
	}
	repo, address, err := gitwatch.OriginRepo(ctx, p.r)
	if err != nil {
		return err
	}
	pr, err := gitwatch.FindOpenPR(ctx, p.r, repo, p.branch.Name, p.branch.BaseName)
	if err != nil && !errors.Is(err, gitwatch.ErrNoPR) {
		return err
	}
	item, err := p.ownItem()
	if err != nil {
		return err
	}
	if err := propen.Push(ctx, p.r, address, p.branch); err != nil {
		return err
	}
	verb := "Opened"
	if pr != nil {
		verb = "Updated"
	}
	if pr, err = propen.Publish(ctx, p.r, repo, p.branch, pr, p.title, p.body); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s pull request #%d: %s\n", verb, pr.Number, pr.URL)
	if err := p.reviewed(ctx, reviewers, pr, item); err != nil {
		return fmt.Errorf("%w\n%s", err, propen.State(ctx, p.r, repo, pr.Number))
	}
	return nil
}

// checkBranch reads the branch and applies the rules. It prints each finding
// and each notice, and fails while a finding is not overridden.
func checkBranch(ctx context.Context, out io.Writer, f prOpenFlags) (*prOpen, error) {
	overrides, err := prready.ParseOverrides(f.overrides)
	if err != nil {
		return nil, err
	}
	p, err := newPROpen(ctx, out, f)
	if err != nil {
		return nil, err
	}
	if f.item != "" {
		if err := p.assign(ctx, f.item); err != nil {
			return nil, err
		}
	}
	if err := p.sayItem(); err != nil {
		return nil, err
	}
	in, err := prready.NewInput(p.owner, p.branch)
	if err != nil {
		return nil, err
	}
	in.Title, in.Body, in.Reasons = p.title, p.body, overrides.Reasons()
	in.OpenPulls = p.openPulls(ctx, in)
	p.skipMerged(ctx, &in)
	open, overridden := overrides.Split(prready.Check(in))
	for _, f := range overridden {
		fmt.Fprintf(out, "overridden (%s): [%s] %s\n", overrides[f.Rule], f.Rule, f.Reason)
	}
	for _, f := range open {
		fmt.Fprintf(out, "[%s] %s\n    fix: %s\n", f.Rule, f.Reason, f.Fix)
	}
	p.notices = prready.NoticeLines(prready.Notices(in))
	for _, line := range p.notices {
		fmt.Fprintf(out, "notice: %s\n", line)
	}
	if len(open) > 0 {
		return nil, fmt.Errorf("%d findings: fix them, or pass a rule with --override '<rule>=<reason>'", len(open))
	}
	fmt.Fprintf(out, "Checks passed: %d commits against %s.\n", len(p.branch.Commits), p.branch.Base)
	p.body += overrides.Describe(overridden)
	return p, nil
}

// newPROpen reads what the run works on: the description, the store and the
// checked-out branch.
func newPROpen(ctx context.Context, out io.Writer, f prOpenFlags) (*prOpen, error) {
	body, err := os.ReadFile(f.bodyFile)
	if err != nil {
		return nil, err
	}
	top, err := gitwatch.Git(ctx, gitwatch.ExecRunner{}, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	p := &prOpen{out: out, top: strings.TrimSpace(top), title: f.title, body: string(body)}
	p.r = gitwatch.ExecRunner{Dir: p.top, Timeout: prCallTimeout}
	dir, err := locateWipnoteDir(!f.check) // --check makes no store and needs none
	if err == nil {
		p.owner = filepath.Dir(dir)
	} else if !f.check {
		return nil, err
	}
	p.branch, err = prready.Read(ctx, p.r, f.base)
	return p, err
}

// ownItem returns the work item that owns the branch, in the store and nowhere
// else: the recorded one, or the active item, which then owns it. The review
// is kept there, so without an item the run stops before anything is public.
func (p *prOpen) ownItem() (string, error) {
	active, err := p.activeItem()
	if err != nil {
		return "", err
	}
	item, err := gitlink.Adopt(p.owner, p.branch.Name, active)
	if err != nil {
		return "", err
	}
	if item == "" {
		return "", errors.New("no work item owns this branch, and the review is kept on one: wipnote feature start <id>, or pass --item <id>")
	}
	return item, nil
}

// reviewed makes sure that the item holds a review of these files, prints the
// report and fails unless its verdict passes.
func (p *prOpen) reviewed(ctx context.Context, reviewers []string, pr *gitwatch.OpenPR, item string) error {
	notes, err := readNotes(item)
	if err != nil {
		return err
	}
	rec, kept := propen.FindPass(texts(notes), p.branch.Tree, p.branch.BaseName)
	if kept {
		fmt.Fprintf(p.out, "These files were reviewed already, at commit %s.\n", rec.Commit)
		report, err := p.report(rec.Run)
		if err != nil {
			report = "The report is no longer on this machine: " + err.Error()
		}
		p.print(rec, report)
	} else if rec, err = p.review(ctx, reviewers, pr, item); err != nil {
		return err
	}
	if !rec.Pass() {
		return fmt.Errorf("the verdict is %q: fold each fix into its commit and run wipnote pr open again", rec.Result)
	}
	fmt.Fprintf(p.out, "Pull request #%d waits for a person's decision. To agree: wipnote pr ready --base %s\n", pr.Number, usage.ShellQuote(pr.Base))
	return nil
}

func (p *prOpen) print(rec propen.Record, report string) {
	fmt.Fprintf(p.out, "Review by %s:\n\n%s\n\nVerdict: %s\n", rec.Reviewer, strings.TrimSpace(report), rec.Verdict)
}

func texts(notes models.ProgressNotes) []string {
	var out []string
	for _, n := range notes {
		out = append(out, n.Text)
	}
	return out
}
