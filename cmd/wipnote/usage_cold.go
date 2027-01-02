package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/spf13/cobra"
)

type usageColdOpts struct {
	session    string
	transcript string
	fresh      bool
	force      bool
	newSession bool
	jsonOut    bool
	draftStdin bool
	stdin      io.Reader // where draftStdin reads the draft
}

// usageColdCmd reports whether a session's prompt cache has expired and,
// with --fresh-start, prepares the fresh start the orchestra mod's button
// runs: it writes the handoff the next session picks up and hands back the
// prompt the cold-resume guard held. With --new-session it also opens that
// session in a new herdr tab, so this one is kept.
func usageColdCmd() *cobra.Command {
	var o usageColdOpts
	cmd := &cobra.Command{
		Use:   "cold",
		Short: "Say whether resuming this session rewrites an expired cache, and prepare a fresh start",
		Long: `Read the session's transcript tail and report whether the prompt cache has
expired, what resuming costs against a fresh session with the handoff, and
the prompt the cold-resume guard held, if any.

  --fresh-start   check readiness before saving the handoff for /clear
                  and taking the held prompt. Missing facts stop the switch.
  --force         report missing facts and proceed with manual --fresh-start
                  only, without --new-session
  --new-session   with --fresh-start: open a new herdr tab running
                  ` + "`wipnote claude --handoff-from <session>`" + `, which takes the
                  handoff and the held prompt; this session is kept. "opened"
                  names the new terminal. It is empty when no tab was opened,
                  and then the result is the same as without this flag. With
                  "uncertain" check for the tab. The result includes the
                  prompt only if this command took it first
  --draft-stdin   with --new-session: read the unsent text of this session's
                  prompt box from stdin, for the new session's box. With
                  "draft_saved" and a tab that opened, it is on its way there

The session defaults to $CLAUDE_CODE_SESSION_ID.`,
		RunE: func(_ *cobra.Command, _ []string) error {
			if o.force && (!o.fresh || o.newSession) {
				return errors.New("--force requires manual --fresh-start without --new-session")
			}
			if o.newSession && !o.fresh {
				return errors.New("--new-session needs --fresh-start")
			}
			if o.draftStdin && !o.newSession {
				return errors.New("--draft-stdin needs --new-session")
			}
			o.stdin = os.Stdin
			return runUsageCold(os.Stdout, o, time.Now())
		},
	}
	cmd.Flags().StringVar(&o.session, "session", "", "Claude Code session id (default $CLAUDE_CODE_SESSION_ID)")
	cmd.Flags().StringVar(&o.transcript, "transcript", "", "Transcript path (default: found by session id)")
	cmd.Flags().BoolVar(&o.force, "force", false, "With manual --fresh-start, print missing facts and proceed anyway")
	cmd.Flags().BoolVar(&o.fresh, "fresh-start", false, "Write the handoff and take the held prompt")
	cmd.Flags().BoolVar(&o.newSession, "new-session", false, "With --fresh-start: open the new session in a new herdr tab")
	cmd.Flags().BoolVar(&o.draftStdin, "draft-stdin", false, "With --new-session: read the prompt box's unsent text from stdin")
	cmd.Flags().BoolVar(&o.jsonOut, "json", false, "Output JSON")
	return cmd
}

func runUsageCold(w io.Writer, o usageColdOpts, now time.Time) error {
	sid := agent.NormaliseSessionID(o.session)
	if sid == "" {
		sid = agent.NormaliseSessionID(os.Getenv("CLAUDE_CODE_SESSION_ID"))
	}
	if sid == "" {
		return errors.New("no session: pass --session or run inside Claude Code")
	}
	transcript := o.transcript
	if transcript == "" {
		transcript = findTranscript(usage.DefaultProjectsRoot(), sid)
	}
	cwd, _ := os.Getwd()
	projectDir := hooks.ResolveProjectDir(cwd, sid)
	var st hooks.ColdStatus
	switch {
	case o.newSession:
		draft := ""
		if o.draftStdin {
			draft = readDraft(o.stdin)
		}
		ns := startNewSession(projectDir, sid, transcript, draft, now)
		if o.jsonOut {
			return json.NewEncoder(w).Encode(ns)
		}
		if ns.Opened != "" {
			fmt.Fprintln(w, "new session opened in "+ns.Opened)
			return nil
		}
		fmt.Fprintln(w, "no new session opened: "+ns.OpenError)
		if ns.NotReady != "" {
			return nil
		}
		st = ns.ColdStatus
	case o.fresh:
		st = hooks.ManualFreshStart(projectDir, sid, transcript, now, o.force)
	default:
		st = hooks.ColdResumeStatus(projectDir, sid, transcript, now)
	}
	if o.jsonOut {
		return json.NewEncoder(w).Encode(st)
	}
	printColdStatus(w, st)
	return nil
}

// printColdStatus is the text form of a cold status.
func printColdStatus(w io.Writer, st hooks.ColdStatus) {
	if st.NotReady != "" {
		fmt.Fprintln(w, st.NotReady)
		if st.Handoff == "" {
			return
		}
	}
	switch {
	case st.FreshStart:
		fmt.Fprintln(w, st.Label)
	case st.Cold && st.Context <= 0:
		fmt.Fprintln(w, "cache cold, context size unknown")
	case st.Cold:
		fmt.Fprintf(w, "cache cold, context %s tokens: below the fresh-start threshold\n", usage.HumanTokens(float64(st.Context)))
	case !st.WarmUntil.IsZero():
		fmt.Fprintf(w, "cache warm until %s\n", st.WarmUntil.Local().Format("15:04:05"))
	default:
		fmt.Fprintln(w, "no calls found for this session")
	}
	if st.Handoff != "" {
		fmt.Fprintln(w, "handoff: "+st.Handoff)
	}
	if st.Prompt != "" {
		fmt.Fprintln(w, "held prompt:\n"+st.Prompt)
	}
}

// findTranscript returns <root>/<project folder>/<session>.jsonl, or "".
func findTranscript(root, sessionID string) string {
	matches, _ := filepath.Glob(filepath.Join(root, "*", sessionID+".jsonl"))
	var best string
	var bestMod time.Time
	for _, m := range matches {
		if fi, err := os.Stat(m); err == nil && fi.ModTime().After(bestMod) {
			best, bestMod = m, fi.ModTime()
		}
	}
	return best
}
