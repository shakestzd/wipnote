package main

import (
	"fmt"
	"io"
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
	if why := delegateLoadRefusal(cmd.ErrOrStderr(), settings); why != "" {
		return fmt.Errorf("delegate: %s. Please wait or use --force-load", why)
	}
	return nil
}

// delegateLoadRefusal is the load guard: why no local worker may start now,
// or "" when there is room. A reading that fails is a warning on errOut.
func delegateLoadRefusal(errOut io.Writer, settings oneshot.Settings) string {
	m, err := readMachineLoad()
	if err != nil {
		for failure := range strings.SplitSeq(err.Error(), "\n") {
			fmt.Fprintf(errOut, "warning: cannot check local load: %s\n", failure)
		}
	}
	return m.Refusal(session.PlaceHost, settings.LoadLimits)
}
