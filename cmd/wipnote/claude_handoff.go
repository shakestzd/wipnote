package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/spf13/cobra"
)

// handoffSource is what a launch continues.
type handoffSource struct {
	session string
	draft   string // the file with the unsent prompt text this launch carries, or ""
}

// addHandoffFromFlag adds --handoff-from. It starts a new session in the plain
// mode, so it does not combine with the flags that pick another session or mode.
func addHandoffFromFlag(cmd *cobra.Command, from *handoffSource) {
	cmd.Flags().StringVar(&from.draft, "handoff-draft", "", "With --handoff-from: the file with the unsent prompt text a fresh start saved for this launch")
	cmd.Flags().StringVar(&from.session, "handoff-from", "", "Start a new session, in place, with the handoff and the work item claim of this session id (which may still be running) and any prompt held there")
	for _, other := range []string{"resume", "continue", "init", "auto", "dev"} {
		cmd.MarkFlagsMutuallyExclusive("handoff-from", other)
	}
}

// launchClaudeHandoff starts a new session that continues from.session. It runs
// in place, where that session works, so no launch chooser or new worktree
// stands between the button and the session.
func launchClaudeHandoff(args []string, from handoffSource, name, workItem, workDir string, noOrchestrator bool) error {
	// A herdr pane can inherit the environment of the session that started herdr.
	for _, k := range session.ScrubbedEnv {
		_ = os.Unsetenv(k)
	}
	if workDir == "" {
		cwd, _ := os.Getwd()
		workDir = handoffWorkDir(cwd)
	}
	child, wipnoteRoot, err := claudeLaunchDirs(workDir)
	if err != nil {
		return err
	}
	claim, err := takeHandoff(launchRoot(wipnoteRoot, child), from.session, time.Now(), os.Stderr)
	if err != nil {
		return err
	}
	err = launchClaudeDefault(withFirstPrompt(args, claim.Text), "", name, workItem, workDir, true, noOrchestrator,
		hooks.HandoffFromEnv+"="+from.session, hooks.HandoffPromptEnv+"="+claim.File, hooks.HandoffDraftEnv+"="+from.draft)
	if err != nil { // claude did not start: an exit status of claude's own is no error here
		restorePrompt(claim, os.Stderr)
	}
	return err
}

// restorePrompt puts a claimed prompt back, or says where it is when a newer
// one is held.
func restorePrompt(claim hooks.PromptClaim, warn io.Writer) {
	if left := claim.Restore(); left != "" {
		fmt.Fprintln(warn, "wipnote: the prompt this launch took could not be put back. It is at "+left)
	}
}

// handoffWorkDir is the linked worktree cwd is in, or "" for the project root:
// a plain launch from a worktree runs in the main checkout, which would move
// the work to another branch. A submodule is part of the checkout that holds it.
func handoffWorkDir(cwd string) string {
	main := paths.ResolveViaGitCommonDir(cwd)
	top := paths.CheckoutRoot(cwd)
	if main == "" || top == "" || sameFolder(top, paths.CodeRoot(main)) {
		return ""
	}
	return top
}

func sameFolder(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// takeHandoff checks that session from has a handoff to give and claims the
// prompt held there. A prompt it cannot judge stays where it is, and warn says so.
func takeHandoff(projectDir, from string, now time.Time, warn io.Writer) (hooks.PromptClaim, error) {
	if err := hooks.OfferHandoff(projectDir, from, now); err != nil {
		return hooks.PromptClaim{}, err
	}
	claim := hooks.ClaimHeldPrompt(projectDir, from, findTranscript(usage.DefaultProjectsRoot(), from))
	if claim.Unsent != "" {
		fmt.Fprintf(warn, "wipnote: a prompt held in session %s was not sent, because its age is unknown. It is at %s\n", from, claim.Unsent)
	}
	return claim, nil
}

// withFirstPrompt appends prompt as the session's first prompt, after "--", so
// claude reads one that starts with "-" as text.
func withFirstPrompt(args []string, prompt string) []string {
	if prompt == "" {
		return args
	}
	return append(args, "--", prompt)
}
