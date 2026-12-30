package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// linkRunner is the gh runner behind the work-item PR lookups in
// `check --gate` and `<type> show`. Neither command runs from a hook (hooks
// are `wipnote hook <handler>`), so gh is never called on a hook path.
// TestMain swaps in a runner with no gh.
var linkRunner gitwatch.Runner = gitwatch.ExecRunner{}

// itemLink is the item with the branches the store records for it. A record
// that cannot be read is an error: without it a lookup would send the id to
// GitHub. No store here means that nothing is recorded.
func itemLink(id string) (gitwatch.ItemLink, error) {
	link := gitwatch.ItemLink{ID: id}
	dir, err := findExistingWipnoteDir()
	if err != nil {
		return link, nil
	}
	all, err := gitlink.Branches(filepath.Dir(dir))
	for _, b := range all {
		if b.ItemID == id {
			link.Branches = append(link.Branches, b.Name)
		}
	}
	return link, err
}

// writeGatePRWarning prints the one WARN line when workItemID's linked PR
// has failed or cancelled checks, a conflict or unresolved threads. No
// work item, no PR, no gh or any gh failure prints nothing; the lookup is
// capped at gitwatch.LinkTimeout. It never fails the gate.
func writeGatePRWarning(w io.Writer, r gitwatch.Runner, workItemID string) {
	if !gitwatch.WorkItemPattern.MatchString(workItemID) {
		return
	}
	link, err := itemLink(workItemID)
	if err != nil {
		fmt.Fprintf(w, "WARN: the linked PR was not looked up: %v\n", err)
		return
	}
	if line := gitwatch.GateWarning(context.Background(), r, link, gitwatch.LinkTimeout); line != "" {
		fmt.Fprintln(w, line)
	}
}

// printLinkedPRLine prints "  PR #N <state> · CI <counts>" under a work
// item's show header when a linked PR is found; any failure prints nothing.
// The lookup is capped at gitwatch.ShowTimeout.
func printLinkedPRLine(w io.Writer, r gitwatch.Runner, id string) {
	if !gitwatch.WorkItemPattern.MatchString(id) {
		return
	}
	link, err := itemLink(id)
	if err != nil {
		return
	}
	if line := gitwatch.ShowLine(context.Background(), r, link, gitwatch.ShowTimeout); line != "" {
		fmt.Fprintf(w, "  %s\n", line)
	}
}

// runCIStatusWorkItem resolves id to its linked PR and writes the usual
// snapshot for it.
func runCIStatusWorkItem(ctx context.Context, w io.Writer, r gitwatch.Runner, id string, jsonOut bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	link, err := itemLink(id)
	if err != nil {
		return err
	}
	snap, err := gitwatch.BuildSnapshotForWorkItem(ctx, r, link, time.Now)
	if err != nil {
		return err
	}
	if jsonOut {
		return writeJSON(w, snap)
	}
	writeSnapshotText(w, snap)
	return nil
}
