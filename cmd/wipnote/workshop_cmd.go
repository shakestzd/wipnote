package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/gate"
	"github.com/shakestzd/wipnote/internal/workshop"
	"github.com/spf13/cobra"
)

// workshopCmd returns `wipnote workshop`.
func workshopCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workshop",
		Short: "Keep drafts and small tools in one lasting, searchable place",
		Long: `Keep drafts, documents and small tools in one lasting, searchable place.

A harness deletes its private temporary folders, and the next session builds the
same tool again. The workshop is ` + "`~/.wipnote/workshop/<project>/<name>/`" + `: one
folder per draft or tool, outside every repo and every wipnote store. Write there
with any tool. Search it before you build something.

  wipnote workshop find csv import
  wipnote workshop new csv-import --purpose "Load a CSV into the store"
  wipnote workshop list
  wipnote workshop show csv-import`,
	}
	cmd.AddCommand(workshopNewCmd(), workshopFindCmd(), workshopListCmd(), workshopShowCmd())
	return cmd
}

func workshopStore() workshop.Store { return workshop.Store{Dir: paths.WorkshopDir()} }

// workshopOwner is the folder that says which project a command works for: the
// owner of the store in use, or the current folder in a project without one.
func workshopOwner() (string, error) {
	wipnoteDir, err := findExistingWipnoteDir()
	if err == nil {
		return filepath.Dir(wipnoteDir), nil
	}
	if !errors.Is(err, paths.ErrNoStore) {
		return "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if paths.InAppHome(cwd) {
		return "", fmt.Errorf("%s belongs to no project: run this from the project's own folder", cwd)
	}
	return cwd, nil
}

func workshopNewCmd() *cobra.Command {
	var purpose string
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Make a folder for a draft or tool, and print its path",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, err := workshopOwner()
			if err != nil {
				return err
			}
			project, codeRoot := paths.WorkshopProject(owner)
			entry, err := workshopStore().New(project, workshop.Entry{
				Name: args[0], Purpose: purpose, Project: codeRoot, CreatedAt: time.Now().UTC().Truncate(time.Second),
				WorkItem: gate.ActiveWorkItemForGate(owner, hooks.EnvSessionID(""), db.NormaliseAgentID(os.Getenv("WIPNOTE_AGENT_ID"))),
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), entry.Path)
			return nil
		},
	}
	cmd.Flags().StringVar(&purpose, "purpose", "", "one line that says what this is for, so a later search finds it (required)")
	return cmd
}

func workshopFindCmd() *cobra.Command {
	var limit int
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "find <words>...",
		Short: "Search this project's workshop and saved scratch copies",
		Long: fmt.Sprintf(`Search this project's workshop and saved scratch copies.

An entry matches when its name, purpose and files hold every word. Workshop
entries come first, then saved scratch copies. The search skips binary files,
links, node_modules, .git and files over %d KB.`, workshop.MaxFileBytes>>10),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, err := workshopScope(all)
			if err != nil {
				return err
			}
			sources, err := scratchSources(all)
			warnWorkshop(cmd.ErrOrStderr(), err)
			hits, err := workshopStore().Find(strings.Join(args, " "), project, sources, limit)
			warnWorkshop(cmd.ErrOrStderr(), err)
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(hits)
			}
			printWorkshopHits(cmd.OutOrStdout(), hits, all)
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 10, "the most matches to print")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the matches as JSON")
	cmd.Flags().BoolVar(&all, "all", false, "search every project, and name the project of each match")
	return cmd
}

func printWorkshopHits(out io.Writer, hits []workshop.Hit, withProject bool) {
	if len(hits) == 0 {
		fmt.Fprintln(out, "Nothing holds every word. 'wipnote workshop new <name> --purpose \"...\"' makes a place for it.")
		return
	}
	for _, hit := range hits {
		fmt.Fprintf(out, "%s  %s%s\n", hit.Kind, hit.Name, projectSuffix(hit.Project, withProject))
		if hit.Purpose != "" {
			fmt.Fprintf(out, "  %s\n", hit.Purpose)
		}
		if hit.Kind == workshop.KindWorkshop {
			fmt.Fprintf(out, "  %s\n", hit.Path)
		}
		if hit.File != "" {
			fmt.Fprintf(out, "  %s:%d: %s\n", hit.File, hit.Line, hit.Snippet)
		}
		fmt.Fprintln(out)
	}
}

// projectSuffix names the project of one line of a listing that mixes projects.
func projectSuffix(project string, show bool) string {
	if !show {
		return ""
	}
	return "  (" + project + ")"
}

// workshopScope is the folder name of the project a command reads, or "" for
// every project.
func workshopScope(all bool) (string, error) {
	if all {
		return "", nil
	}
	owner, err := workshopOwner()
	if err != nil {
		return "", err
	}
	project, _ := paths.WorkshopProject(owner)
	return project, nil
}

func workshopListCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List this project's entries, or every project's with --all",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := workshopEntries(all)
			if err != nil && entries == nil {
				return err
			}
			warnWorkshop(cmd.ErrOrStderr(), err)
			out := cmd.OutOrStdout()
			if len(entries) == 0 {
				fmt.Fprintln(out, "No entry yet. 'wipnote workshop new <name> --purpose \"...\"' makes one.")
			}
			for _, e := range entries {
				fmt.Fprintf(out, "%s%s  %s\n  %s\n", e.Name, projectSuffix(e.Project, all), e.PurposeText(), e.Path)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "list the entries of every project, and name each project")
	return cmd
}

func workshopEntries(all bool) ([]workshop.Entry, error) {
	project, err := workshopScope(all)
	if err != nil {
		return nil, err
	}
	if project == "" {
		return workshopStore().List()
	}
	return workshopStore().ListProject(project)
}

func workshopShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show an entry's record and top-level files",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entry, err := lookupWorkshopEntry(cmd.ErrOrStderr(), args[0])
			if err != nil {
				return err
			}
			items, err := os.ReadDir(entry.Path)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "name:     %s\npurpose:  %s\nproject:  %s\n", entry.Name, entry.PurposeText(), entry.Project)
			if entry.WorkItem != "" {
				fmt.Fprintf(out, "item:     %s\n", entry.WorkItem)
			}
			if !entry.CreatedAt.IsZero() {
				fmt.Fprintf(out, "created:  %s\n", entry.CreatedAt.Format(time.RFC3339))
			}
			fmt.Fprintf(out, "path:     %s\nfiles:\n", entry.Path)
			for _, item := range items {
				name := item.Name()
				if item.IsDir() {
					name += "/"
				}
				fmt.Fprintf(out, "  %s\n", name)
			}
			return nil
		},
	}
}

// lookupWorkshopEntry finds name in this project, then in every other one. Two
// other projects with the same name are an error that gives both paths.
func lookupWorkshopEntry(warn io.Writer, name string) (workshop.Entry, error) {
	if owner, err := workshopOwner(); err == nil { // outside a project, every project is another one
		project, _ := paths.WorkshopProject(owner)
		if e, err := workshopStore().Get(project, name); err == nil || !errors.Is(err, workshop.ErrNotFound) {
			return e, err
		}
	}
	entries, err := workshopStore().List()
	warnWorkshop(warn, err)
	var found []workshop.Entry
	var where []string
	for _, e := range entries {
		if e.Name == name {
			found, where = append(found, e), append(where, "\n  "+e.Path)
		}
	}
	switch len(found) {
	case 0:
		return workshop.Entry{}, fmt.Errorf("%w: %q ('wipnote workshop list' lists them)", workshop.ErrNotFound, name)
	case 1:
		return found[0], nil
	}
	return workshop.Entry{}, fmt.Errorf("%d projects have an entry named %q:%s", len(found), name, strings.Join(where, ""))
}

// warnWorkshop prints what a listing or search could not read. What it could
// read is still good, so this never fails the command.
func warnWorkshop(w io.Writer, err error) {
	if err != nil {
		fmt.Fprintf(w, "wipnote: warning: %v\n", err)
	}
}
