package main

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/spf13/cobra"
)

// scratchCmd groups the commands over saved scratch drafts. core/scratch owns
// the drafts and their manifests; these commands only choose and print.
func scratchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scratch",
		Short: "Find, read, keep and expire scratch drafts saved from earlier sessions",
		Long: `When a turn ends, wipnote saves the documents a session wrote in its
scratchpad. These commands find and read those saved drafts from any later
session.`,
	}
	cmd.AddCommand(scratchListCmd(), scratchShowCmd(), scratchKeepCmd(), scratchPruneCmd(), scratchImportCmd())
	return cmd
}

func scratchShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <session> <path>",
		Short: "Print one saved draft",
		Long: `Print the saved copy of one draft. Take <session> and <path> from
'wipnote scratch list'.

A file that was listed and not saved has no copy to print. The error then names
its original path in the scratchpad.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			storeDir, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			data, err := readSavedDraft(storeDir, args[0], path.Clean(filepath.ToSlash(args[1])))
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}
}

// readSavedDraft returns the saved copy of one draft.
func readSavedDraft(storeDir, sessionID, rel string) ([]byte, error) {
	drafts, err := scratch.Drafts(storeDir, scratch.Filter{SessionID: sessionID})
	for _, d := range drafts {
		if d.Path == rel {
			return d.Read()
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("session %s lists no file %q; see 'wipnote scratch list --session %s'", sessionID, rel, sessionID)
}

// splitSaved separates rows with a saved copy from rows without one.
func splitSaved(drafts []scratch.Draft) (saved, unsaved []scratch.Draft) {
	for _, d := range drafts {
		if d.Saved {
			saved = append(saved, d)
		} else {
			unsaved = append(unsaved, d)
		}
	}
	return saved, unsaved
}

// warnScratch prints the damaged manifests that a listing left out.
func warnScratch(cmd *cobra.Command, err error) {
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: some drafts are left out: %v\n", err)
	}
}

// printableName is a file name that stays on one line: a name with a control
// character is shown quoted.
func printableName(name string) string {
	if strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(name)
	}
	return name
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_./@%+=:,-]+$`)

// shellArg writes a file path as one shell argument that is safe to paste,
// on one line and with no backtick, so it also fits a Markdown code span.
func shellArg(s string) string {
	if strings.HasPrefix(s, "-") {
		s = "./" + s // not a flag
	}
	switch {
	case plainArg.MatchString(s):
		return s
	case printableName(s) == s && !strings.ContainsAny(s, "'`"):
		return "'" + s + "'"
	}
	q := strconv.Quote(s)
	q = strings.ReplaceAll(q[1:len(q)-1], "'", `\'`)
	return "$'" + strings.ReplaceAll(q, "`", `\x60`) + "'"
}
