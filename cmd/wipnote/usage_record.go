package main

import (
	"errors"
	"io"

	"github.com/shakestzd/wipnote/internal/limits"
	"github.com/spf13/cobra"
)

// This account-wide write needs no project repair or session registration.
func isUsageRecord(cmd *cobra.Command) bool {
	return cmd.Name() == "record" && cmd.HasParent() && cmd.Parent().Name() == "usage"
}

func usageRecordCmd() *cobra.Command {
	return &cobra.Command{
		Use: "record", Hidden: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			const maxBytes = 16 << 10
			data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxBytes+1))
			if err != nil {
				return err
			}
			if len(data) > maxBytes {
				return errors.New("usage record: input exceeds 16 KiB")
			}
			snaps := limits.FromSessionUsage(data, usageNow())
			if len(snaps) == 0 {
				return errors.New("usage record: no valid limits")
			}
			return limits.DefaultStore().AppendChanged(snaps...)
		},
	}
}
