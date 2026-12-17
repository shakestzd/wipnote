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
	jsonOut    bool
}

// usageColdCmd reports whether a session's prompt cache has expired and,
// with --fresh-start, prepares the fresh start the orchestra mod's button
// runs: it writes the handoff the session after /clear picks up and hands
// back the prompt the cold-resume guard held.
func usageColdCmd() *cobra.Command {
	var o usageColdOpts
	cmd := &cobra.Command{
		Use:   "cold",
		Short: "Say whether resuming this session rewrites an expired cache, and prepare a fresh start",
		Long: `Read the session's transcript tail and report whether the prompt cache has
expired, what resuming costs against a fresh session with the handoff, and
the prompt the cold-resume guard held, if any.

  --fresh-start   write the handoff the next session picks up after /clear
                  and take the held prompt (it is returned once)

The session defaults to $CLAUDE_CODE_SESSION_ID.`,
		RunE: func(_ *cobra.Command, _ []string) error { return runUsageCold(os.Stdout, o, time.Now()) },
	}
	cmd.Flags().StringVar(&o.session, "session", "", "Claude Code session id (default $CLAUDE_CODE_SESSION_ID)")
	cmd.Flags().StringVar(&o.transcript, "transcript", "", "Transcript path (default: found by session id)")
	cmd.Flags().BoolVar(&o.fresh, "fresh-start", false, "Write the handoff and take the held prompt")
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
	if o.fresh {
		st = hooks.PrepareFreshStart(projectDir, sid, transcript, now)
	} else {
		st = hooks.ColdResumeStatus(projectDir, sid, transcript, now)
	}
	if o.jsonOut {
		return json.NewEncoder(w).Encode(st)
	}
	switch {
	case st.FreshStart:
		fmt.Fprintln(w, st.Label)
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
	return nil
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
