package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/spf13/cobra"
)

func switchSession() (string, string, error) {
	sid := agent.NormaliseSessionID(os.Getenv("CLAUDE_CODE_SESSION_ID"))
	if sid == "" {
		return "", "", errors.New("run inside Claude Code")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	return hooks.ResolveProjectDir(cwd, sid), sid, nil
}

func usageKeepCmd() *cobra.Command {
	return &cobra.Command{Use: "keep", Short: "Keep this Claude session at the fresh-start threshold", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			dir, sid, err := switchSession()
			if err != nil {
				return err
			}
			if err := hooks.KeepSession(dir, sid); err != nil {
				return err
			}
			_, err = fmt.Fprintf(c.OutOrStdout(), "Keeping session %s. Resend any held prompt here.\n", sid)
			return err
		}}
}

func usageSwitchCmd() *cobra.Command {
	var pending, manual bool
	cmd := &cobra.Command{Use: "switch", Hidden: true, Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			dir, sid, err := switchSession()
			if err != nil {
				return err
			}
			out := json.NewEncoder(c.OutOrStdout())
			if pending {
				return out.Encode(map[string]string{"prompt": hooks.PendingSwitch(dir, sid)})
			}
			if manual {
				if err := hooks.ManualSwitch(dir, sid); err != nil {
					return err
				}
				return out.Encode(struct{}{})
			}
			e := &hooks.CloudEvent{Harness: hooks.HarnessClaude, SessionID: sid, Prompt: readDraft(c.InOrStdin()), TranscriptPath: findTranscript(usage.DefaultProjectsRoot(), sid)}
			return out.Encode(hooks.PrepareSwitch(dir, e))
		}}
	cmd.Flags().BoolVar(&pending, "pending", false, "Read the pending prompt after a clear")
	cmd.Flags().BoolVar(&manual, "manual", false, "Wait for a typed clear")
	cmd.MarkFlagsMutuallyExclusive("pending", "manual")
	return cmd
}
