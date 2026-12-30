package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/spf13/cobra"
)

// scratchCmd returns `wipnote scratch`.
func scratchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scratch",
		Short: "Manage the saved copies of sessions' scratch files",
	}
	cmd.AddCommand(scratchImportCmd())
	return cmd
}

func scratchImportCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Save scratch files that earlier sessions only listed",
		Long: `Save scratch files that earlier sessions only listed.

wipnote saves a session's drafts and scripts each time a turn ends. Earlier
releases listed scripts without saving them. This command goes through this
project's scratch manifests and saves what is still on disk, in the folder each
manifest records. It reads a folder only when the session id is in its path or a
file the session recorded is still there unchanged. The size, depth and secret checks of a normal pass hold. A second run saves nothing new.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			storeDir, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			sessions, err := scratch.Import(storeDir, dryRun)
			if failed := printScratchImport(cmd.OutOrStdout(), sessions, dryRun); failed > 0 {
				err = errors.Join(err, fmt.Errorf("files not saved: %d; the next import tries them again", failed))
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "say what would be saved and write nothing")
	return cmd
}

// printScratchImport prints one line a session and one for each file that could
// not be saved, then the totals. It returns the number of those files.
func printScratchImport(out io.Writer, sessions []scratch.SessionImport, dryRun bool) (failed int) {
	row, end := "saved", ""
	if dryRun {
		row, end = "to save", " Dry run: nothing was written."
	}
	saved, gone, unproven := 0, 0, 0
	for _, s := range sessions {
		switch {
		case s.Gone:
			gone++
			fmt.Fprintf(out, "%s  folder gone\n", s.SessionID)
			continue
		case s.Unproven:
			unproven++
			fmt.Fprintf(out, "%s  folder not proven\n", s.SessionID)
			continue
		}
		saved += s.Saved
		failed += len(s.Failed)
		fmt.Fprintf(out, "%s  %s: %d, skipped: %s\n", s.SessionID, row, s.Saved, skippedText(s.Skipped))
		for _, err := range s.Failed {
			fmt.Fprintf(out, "  failed: %v\n", err)
		}
	}
	fmt.Fprintf(out, "Files %s: %d. Sessions read: %d. Folders gone: %d. Folders not proven: %d.%s\n", row, saved, len(sessions)-gone-unproven, gone, unproven, end)
	return failed
}

// skippedText is the number of skipped files, then each reason with its count.
func skippedText(byReason map[string]int) string {
	total := 0
	var parts []string
	for _, reason := range slices.Sorted(maps.Keys(byReason)) {
		total += byReason[reason]
		parts = append(parts, fmt.Sprintf("%s %d", reason, byReason[reason]))
	}
	if total == 0 {
		return "0"
	}
	return fmt.Sprintf("%d (%s)", total, strings.Join(parts, ", "))
}
