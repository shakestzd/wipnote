package main

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/sessionalias"
)

func sessionAliasCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias",
		Short: "Name sessions without changing their history",
	}
	cmd.AddCommand(sessionAliasSubCmd("set <id-or-alias> <name>", "Set a name by hand and lock it", 2,
		func(s *sessionalias.Store, args []string) (sessionalias.Record, error) {
			return s.Set(args[0], args[1])
		}))
	cmd.AddCommand(sessionAliasSubCmd("show <id-or-alias>", "Show a session's alias record", 1,
		func(s *sessionalias.Store, args []string) (sessionalias.Record, error) {
			r, found, err := s.Get(args[0])
			if err == nil && !found {
				err = fmt.Errorf("session %q has no alias", args[0])
			}
			return r, err
		}))
	cmd.AddCommand(sessionAliasSubCmd("unlock <id-or-alias>", "Let automatic naming change the alias again", 1,
		func(s *sessionalias.Store, args []string) (sessionalias.Record, error) {
			return s.Unlock(args[0])
		}))
	return cmd
}

// sessionAliasSubCmd runs one store operation and prints the resulting record.
// The first argument names the session, by id or unique alias.
func sessionAliasSubCmd(use, short string, nargs int,
	op func(*sessionalias.Store, []string) (sessionalias.Record, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(nargs),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			if args[0], err = resolveSessionRef(dir, args[0]); err != nil {
				return err
			}
			r, err := op(sessionalias.NewStore(dir), args)
			if err != nil {
				return err
			}
			printSessionAlias(cmd.OutOrStdout(), args[0], r)
			return nil
		},
	}
}

func printSessionAlias(w io.Writer, sessionID string, r sessionalias.Record) {
	fmt.Fprintf(w, "session:  %s\nalias:    %s\nsource:   %s\nlocked:   %t\nrevision: %d\nupdated:  %s\n",
		sessionID, r.Alias, r.Source, r.Locked, r.Revision, r.UpdatedAt.Format(time.RFC3339))
	for _, f := range []struct{ label, value string }{
		{"work item", r.WorkItem}, {"track", r.Track}, {"family", r.Family}, {"worker", r.Worker},
	} {
		if f.value != "" {
			fmt.Fprintf(w, "%-10s%s\n", f.label+":", f.value)
		}
	}
}
