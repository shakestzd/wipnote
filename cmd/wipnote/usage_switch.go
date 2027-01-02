package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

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
			text := "Keeping session " + sid + ". Resend any held prompt here.\n" + hooks.KeepNotice(dir, sid)
			_, err = fmt.Fprintln(c.OutOrStdout(), strings.TrimSpace(text))
			return err
		}}
}

func usageSwitchCmd() *cobra.Command {
	var pending, manual, may, cancel, attachment, explicit bool
	var source, id string
	cmd := &cobra.Command{Use: "switch", Hidden: true, Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			dir, sid, err := switchSession()
			if err != nil {
				return err
			}
			out := json.NewEncoder(c.OutOrStdout())
			if attachment {
				return hooks.MarkAttachment(dir, sid, readDraft(c.InOrStdin()))
			}
			if pending {
				return out.Encode(hooks.DeliveryStatus(dir, sid, source, id))
			}
			if manual || cancel {
				change, notice := hooks.CancelSwitch, "Switch cancelled. Your prompt goes back to you."
				if manual {
					change, notice = hooks.WithdrawSwitch, "Prompt held. Type /clear to switch or run wipnote usage keep."
				}
				if err := change(dir, source, id); err != nil {
					return err
				}
				return out.Encode(hooks.SwitchDecision{Action: "leave", Notice: notice})
			}
			if may && explicit {
				st := hooks.ColdResumeStatus(dir, sid, findTranscript(usage.DefaultProjectsRoot(), sid), time.Now())
				return out.Encode(hooks.MaySwitch(dir, sid, source, id, &st))
			}
			if may {
				return out.Encode(hooks.MaySwitch(dir, sid, source, id))
			}
			e := &hooks.CloudEvent{Harness: hooks.HarnessClaude, SessionID: sid, Prompt: readDraft(c.InOrStdin()), TranscriptPath: findTranscript(usage.DefaultProjectsRoot(), sid)}
			return out.Encode(hooks.PrepareSwitch(dir, e))
		}}
	cmd.Flags().BoolVar(&pending, "pending", false, "Read the pending prompt after a clear")
	cmd.Flags().BoolVar(&manual, "manual", false, "Wait for a typed clear")
	cmd.Flags().StringVar(&source, "source", "", "Original session")
	cmd.Flags().StringVar(&id, "delivery", "", "Delivery ID")
	cmd.Flags().BoolVar(&explicit, "explicit", false, "Check an explicit fresh start")
	cmd.Flags().BoolVar(&may, "may-switch", false, "Recheck immediately before clearing")
	cmd.Flags().BoolVar(&cancel, "cancel", false, "Cancel the scheduled clear")
	cmd.Flags().BoolVar(&attachment, "attachment", false, "Pass an attached prompt through the settings hook")
	cmd.MarkFlagsMutuallyExclusive("pending", "manual", "may-switch", "attachment")
	return cmd
}
