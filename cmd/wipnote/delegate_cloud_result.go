package main

import (
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/spf13/cobra"
)

func cloudVerb(cmd *cobra.Command, d session.Deps, verb, name string) (bool, error) {
	svc := cloudService{d}
	row, ok, err := svc.find(name)
	if !ok || err != nil {
		return ok, err
	}
	var out any
	if verb == "stop" {
		out, err = svc.stop(cmd.Context(), row)
	} else {
		out, err = svc.result(cmd.Context(), row)
	}
	if err != nil {
		return true, err
	}
	return true, writeJSON(cmd.OutOrStdout(), out)
}
