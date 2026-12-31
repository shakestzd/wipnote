package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

var readMachineLoad = session.ReadMachineLoad

func registerLoadFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("force-load", false, "start despite local load, swap or worker limits")
}

func checkDelegateLoad(cmd *cobra.Command, settings oneshot.Settings) error {
	if force, _ := cmd.Flags().GetBool("force-load"); force {
		return nil
	}
	m, err := readMachineLoad()
	if err != nil {
		for failure := range strings.SplitSeq(err.Error(), "\n") {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: cannot check local load: %s\n", failure)
		}
	}
	if why := m.Refusal(session.PlaceHost, settings.LoadLimits); why != "" {
		return fmt.Errorf("delegate: %s. Please wait or use --force-load", why)
	}
	return nil
}
