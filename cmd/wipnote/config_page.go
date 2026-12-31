package main

import (
	"fmt"

	"github.com/shakestzd/wipnote/internal/herdrapp"
	"github.com/spf13/cobra"
)

// configPageCmd is `wipnote config page`: the settings files as a page in Herdr.
func configPageCmd() *cobra.Command {
	var replace bool
	cmd := &cobra.Command{
		Use:   "page",
		Short: "Install the Config page into the Herdr app",
		Long: `Copies the wipnote-config mod into ~/.config/herdr-app, or $HERDR_APP_HOME when
set. The page shows and changes the settings files through the config commands.
Open it from Herdr's palette: Config. It refuses when the mod exists and writes
nothing; --replace moves the existing one to a dated folder in that home first.
To remove the page, delete the path it prints.`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := installInHerdr(cmd, herdrapp.ConfigPage, replace, herdrapp.ConfigMod); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "then: herdr-app do tab.new --name Config --mod %s\n", herdrapp.ConfigMod)
			return nil
		},
	}
	cmd.Flags().BoolVar(&replace, "replace", false, "move an existing copy aside instead of refusing")
	return cmd
}
