package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/scratch"
)

// scratchCmd groups the commands over saved scratch drafts. core/scratch owns
// the manifest and the copies; these commands only choose and print.
func scratchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scratch",
		Short: "Find, read and expire scratch drafts saved from earlier sessions",
		Long: `wipnote saves the authored drafts in a session's scratchpad when a turn ends.
These commands find and read the saved copies from any later session.`,
	}
	cmd.AddCommand(scratchListCmd(), scratchShowCmd(), scratchKeepCmd(), scratchPruneCmd(), scratchImportCmd())
	return cmd
}

func scratchShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <session> <path>",
		Short: "Print the saved copy of one draft",
		Long: `Prints the saved copy of one draft. <path> is the name that
'wipnote scratch list' prints. A file that was listed and not saved is an
error that names its original path.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := findExistingWipnoteDir()
			if err != nil {
				return err
			}
			data, err := readSavedDraft(store, args[0], args[1])
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}
}

// readSavedDraft returns the saved copy of path, or says why there is none.
func readSavedDraft(store, session, path string) ([]byte, error) {
	m, err := scratch.Load(store, session)
	if err != nil {
		return nil, err
	}
	row, ok := m.Find(path)
	if !ok {
		return nil, fmt.Errorf("session %s has no scratch file %q; see 'wipnote scratch list --session %s'", session, path, session)
	}
	if !row.HasCopy() {
		return nil, fmt.Errorf("%s was not saved (%s); its original path is %s",
			path, unsavedReason(row), filepath.Join(m.ScratchpadDir, filepath.FromSlash(row.Path)))
	}
	file, err := scratch.CopyPath(store, session, path)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

// unsavedReason says why a row has no copy: what capture wrote, or its state.
func unsavedReason(r scratch.Row) string {
	switch {
	case r.State == scratch.StateExpired:
		return "expired"
	case r.State == scratch.StateGone:
		return r.SkipReason + ", gone"
	}
	return r.SkipReason
}

// draftsForItem are the saved drafts of one work item, newest first.
func draftsForItem(all []scratch.Manifest, store, item string) []scratch.Draft {
	return selectDrafts(all, store, func(d scratch.Draft) bool { return d.HasItem(item) })
}

// selectDrafts are the saved drafts that want accepts, newest first.
func selectDrafts(all []scratch.Manifest, store string, want func(scratch.Draft) bool) []scratch.Draft {
	var out []scratch.Draft
	for _, m := range all {
		for _, d := range m.Drafts(store) {
			if want(d) {
				out = append(out, d)
			}
		}
	}
	scratch.SortNewest(out)
	return out
}

// contextPackDraftLimit is the most saved drafts a context pack names.
const contextPackDraftLimit = 10

// savedDrafts is the context pack section that names an item's saved drafts.
// It never prints a draft: that is unreviewed text, and the pack stays small.
func savedDrafts(store, item string) string {
	all, err := scratch.LoadAll(store)
	drafts := draftsForItem(all, store, item)
	if len(drafts) == 0 && err == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Saved drafts\n\nUnreviewed scratch files from earlier sessions. Print one with its command:\n\n")
	for i, d := range drafts {
		if i == contextPackDraftLimit {
			fmt.Fprintf(&b, "- %d more: `wipnote scratch list --work-item %s`\n", len(drafts)-i, item)
			break
		}
		fmt.Fprintf(&b, "- %s (%s): `wipnote scratch show %s %s`\n",
			draftName(d.Path), draftDay(d.ModTime()), d.SessionID, shellQuote(draftName(d.Path)))
	}
	if err != nil {
		b.WriteString("- Some manifests cannot be read. `wipnote scratch list` names them.\n")
	}
	return b.String() + "\n"
}

// draftName escapes a file name that holds a line end or another control
// character, so a name stays on its line.
func draftName(name string) string {
	if strings.IndexFunc(name, func(r rune) bool { return !strconv.IsPrint(r) }) < 0 {
		return name
	}
	return strconv.Quote(name)
}

func draftDay(t time.Time) string { return t.UTC().Format("2006-01-02") }
