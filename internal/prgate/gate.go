// Package prgate judges an agent's git and gh commands before they run. A
// commit is judged by the rules of prready. What opens a pull request or marks
// one ready is sent to the wipnote command that checks the branch. It only
// reads the clone. What it cannot tell, it lets run.
package prgate

import (
	"context"
	"fmt"
	"strings"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// gate is one command under judgement.
type gate struct {
	ctx   context.Context
	git   gitwatch.ExecRunner // runs in the top folder of the checkout
	rules prready.Input
	call  hooks.PRCall
}

// Judge is hooks.PRGate.
func Judge(ctx context.Context, call hooks.PRCall) hooks.PRVerdict {
	g := gate{ctx: ctx, git: gitwatch.ExecRunner{Dir: call.Dir}, call: call}
	top := g.line("rev-parse", "--show-toplevel")
	if top == "" {
		return hooks.PRVerdict{} // no checkout: git and gh say so themselves
	}
	g.git.Dir = top
	owner := paths.StoreOwnerFor(top)
	var err error
	g.rules, err = prready.NewInput(owner, prready.Branch{})
	if on := g.rules.Hooks; on == nil && owner == "" || on != nil && !*on {
		return hooks.PRVerdict{}
	}
	if call.Action != hooks.PRActionCommit {
		return g.redirect()
	}
	if err != nil {
		return g.unread(err)
	}
	return g.commit()
}

// line is the output of a git command, or "" when it fails.
func (g *gate) line(args ...string) string {
	out, err := gitwatch.Git(g.ctx, g.git, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// redirect sends a pull request command to the wipnote command that checks the
// branch. That one works on origin and the checked-out branch, so what gh would
// do on another repository runs. It reads nothing of the history.
func (g *gate) redirect() hooks.PRVerdict {
	call := g.call
	if !gitwatch.IsOrigin(g.ctx, g.git, call.Repo, call.Host) {
		return hooks.PRVerdict{}
	}
	if strings.Contains(call.Head, ":") && !strings.Contains(call.Head, "://") {
		return g.unchecked("The branch can be in another repository than origin.")
	}
	command, does := "wipnote pr ready", "After the owner agreed, it marks the pull request ready when a review passed for its exact files."
	if call.Action == hooks.PRActionOpen {
		command = "wipnote pr open --title <title> --body-file <file>"
		if call.Base != "" {
			command += " --base " + usage.ShellQuote(call.Base)
		}
		does = "It checks the branch, pushes it, opens the draft and gets the review."
	}
	text := "Blocked by wipnote: " + string(call.Action) + ". Use: " + command + "\n" + does
	if call.Head != "" && call.Head != g.line("branch", "--show-current") {
		text += fmt.Sprintf("\nThe command names %q. The wipnote command works on the checked-out branch, so check that branch out first.", call.Head)
	}
	if call.Repo == "" { // gh can take another remote as its base
		text += "\nWhen gh would work on another repository than origin here, the owner can pass this with PR_READY_ACK."
	}
	return hooks.PRVerdict{Refuse: secretscan.Redact(text)}
}
