package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

func sessionOrganizeCmd() *cobra.Command {
	var apply, all bool
	cmd := &cobra.Command{
		Use:   "organize",
		Short: "Propose an alias for every session; --apply writes them",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			var unread unreadTranscripts
			items, err := organizeItems(dir, &unread)
			if err != nil {
				return err
			}
			proposals, err := sessionalias.NewStore(dir).Organize(items, apply)
			unread.print(cmd.OutOrStdout())
			printProposals(cmd.OutOrStdout(), proposals, apply, all)
			return errors.Join(err, unread.err())
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "Write the proposed aliases")
	cmd.Flags().BoolVar(&all, "all", false, "Also list unchanged and locked sessions")
	return cmd
}

// unreadTranscripts is each transcript that could not be read. The other
// sessions still get their names, and the command then fails.
type unreadTranscripts []string

func (u *unreadTranscripts) add(sessionID string, err error) {
	*u = append(*u, fmt.Sprintf("%-10s%s  %v", "unread", sessionID, err))
}

func (u unreadTranscripts) print(w io.Writer) {
	for _, line := range u {
		fmt.Fprintln(w, line)
	}
}

func (u unreadTranscripts) err() error {
	if len(u) == 0 {
		return nil
	}
	return fmt.Errorf("could not read %d transcript(s), so those sessions keep the name they have", len(u))
}

// organizeItems gathers the context of every ledger session, oldest first. It
// only reads: the ledgers, the work items and the Claude transcripts.
func organizeItems(wipnoteDir string, unread *unreadTranscripts) ([]sessionalias.Item, error) {
	sessions, err := sessionledger.NewStore(wipnoteDir).ReadAll()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(sessions, func(a, b sessionledger.Record) int {
		if c := a.StartedAt.Compare(b.StartedAt); c != 0 {
			return c
		}
		return strings.Compare(a.SessionID, b.SessionID)
	})
	runs, err := delegationledger.NewStore(wipnoteDir).ReadAll()
	if err != nil {
		return nil, err
	}
	workers := map[string]delegationledger.Record{}
	for _, r := range runs {
		for _, sid := range r.WorkerSessions {
			workers[sid] = r
		}
	}
	found, err := ingest.DiscoverSessions("")
	// Without Claude Code there are no transcripts; work items still name sessions.
	if err != nil && !errors.Is(err, ingest.ErrNoClaudeProjects) {
		return nil, err
	}
	projectDir := filepath.Dir(wipnoteDir)
	transcripts := map[string][]ingest.SessionFile{}
	for _, f := range found {
		transcripts[f.SessionID] = append(transcripts[f.SessionID], f)
	}
	items := make([]sessionalias.Item, 0, len(sessions))
	for _, s := range sessions {
		read := organizeContext(projectDir, s.SessionID, workers[s.SessionID], transcripts[s.SessionID], unread)
		items = append(items, sessionalias.Item{SessionID: s.SessionID, Read: read})
	}
	return items, nil
}

// ownTranscript is the transcript of one session of this project, or "" when
// none is. Another project can hold one with the same ID, even the only one. The
// longest of the project's own counts, because a transcript only grows.
func ownTranscript(files []ingest.SessionFile, projectDir string) string {
	slices.SortFunc(files, func(a, b ingest.SessionFile) int { return cmp.Compare(b.Size, a.Size) })
	for _, f := range files {
		if owner := transcriptOwner(f.Path, projectDir); owner != "" && sameFolder(owner, projectDir) {
			return f.Path
		}
	}
	return ""
}

// sameFolder reports whether two paths are one folder, also through a link.
func sameFolder(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// organizeContext reads one session's context each time it is called. The
// transcript is parsed once, and only for a session with no work item title.
func organizeContext(projectDir, sessionID string, run delegationledger.Record, files []ingest.SessionFile,
	unread *unreadTranscripts) func() sessionalias.Context {
	fromTranscript := sync.OnceValue(func() hooks.AliasHint {
		transcript := ownTranscript(files, projectDir)
		if transcript == "" {
			return hooks.AliasHint{}
		}
		result, err := ingest.ParseFile(transcript)
		if err != nil {
			unread.add(sessionID, err)
			return hooks.AliasHint{}
		}
		return hooks.TranscriptAliasHint(projectDir, sessionID, result)
	})
	return func() sessionalias.Context {
		hint := hooks.AliasHint{Role: run.Name, WorkItem: run.WorkItem}
		ctx := hooks.SessionAliasContext(projectDir, sessionID, hint)
		if ctx.Title == "" {
			hint = fromTranscript()
			hint.Role, hint.WorkItem = run.Name, run.WorkItem
			ctx = hooks.SessionAliasContext(projectDir, sessionID, hint)
		}
		return ctx
	}
}

func printProposals(w io.Writer, proposals []sessionalias.Proposal, applied, all bool) {
	counts, locked := map[string]int{}, 0
	for _, p := range proposals {
		label, text := p.Status, p.Alias
		switch {
		case p.Status == sessionalias.StatusLocked && p.Alias != p.Current:
			label, text = "conflict", fmt.Sprintf("locked as %q, context gives %q", p.Current, p.Alias)
		case p.Status == sessionalias.StatusUnknown:
			text = "no work item, title or prompt"
		case p.Collision && p.Status != sessionalias.StatusUnchanged:
			label, text = "conflict", p.Alias+"  (name held by another session, longer suffix)"
		}
		counts[label]++
		if p.Status == sessionalias.StatusLocked {
			locked++
		}
		settled := label == sessionalias.StatusUnchanged || label == sessionalias.StatusLocked
		if all || !settled {
			fmt.Fprintf(w, "%-10s%s  %s\n", label, p.SessionID, text)
		}
	}
	fmt.Fprintf(w, "%d sessions: %d new, %d change, %d conflict, %d unknown\n", len(proposals),
		counts["new"], counts["change"], counts["conflict"], counts["unknown"])
	fmt.Fprintf(w, "unchanged: %d\nlocked: %d\n", counts["unchanged"], locked)
	if !applied {
		fmt.Fprintln(w, "Preview only. Run with --apply to write.")
	}
}
