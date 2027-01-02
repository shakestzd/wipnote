package main

import (
	"errors"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/spf13/cobra"
)

// cloudVerb runs result or stop for a cloud worker. handled is false when name is
// not one. A result that failed is printed before its error is returned.
func cloudVerb(cmd *cobra.Command, d session.Deps, verb, name string) (handled bool, err error) {
	svc := newCloudService(d)
	row, ok, err := svc.Find(name)
	if !ok || err != nil {
		return ok, err
	}
	if verb == "stop" {
		out, err := svc.Stop(cmd.Context(), row)
		if err != nil {
			return true, err
		}
		return true, writeJSON(cmd.OutOrStdout(), out)
	}
	out, err := svc.Result(cmd.Context(), row)
	return true, errors.Join(writeJSON(cmd.OutOrStdout(), out), err)
}

// cloudSent is what send prints for a cloud worker. Status is sent, or unknown
// with the reason in detail: the next report settles it.
type cloudSent struct {
	Run    string `json:"run"`
	Name   string `json:"name"`
	Turn   int    `json:"turn"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func sendCloud(cmd *cobra.Command, d session.Deps, row delegationledger.Record, text string) error {
	s, err := newCloudService(d).Send(cmd.Context(), row, text)
	if err != nil {
		return err
	}
	out := cloudSent{Run: row.ID, Name: row.Name, Turn: s.ReportTurn, Status: "sent"}
	if s.Pending != "" {
		out.Status, out.Detail = "unknown", s.Pending.String()
	}
	return writeJSON(cmd.OutOrStdout(), out)
}
