package main

import (
	"bytes"
	"context"
	"fmt"
	"github.com/shakestzd/wipnote/core/paths"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/scratch"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/blame"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/plan/planyaml"
	"github.com/spf13/cobra"
)

const contextPackCommitLimit = 8
const contextPackFileLimit = 20
const contextPackDraftLimit = 10

// contextPackCmd returns the cobra command for `wipnote context-pack <id>`.
func contextPackCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "context-pack <work-item-id>",
		Short: "Emit a markdown briefing for a dispatched agent picking up a work item",
		Long: `Produces a structured GFM briefing covering all context a subagent
needs to pick up a work item: claim command, branch-sync state, description,
code surface, recent commits, open plan questions, and the names of saved
scratch drafts.

Accepts partial IDs (e.g. feat-55d3 resolves to feat-55d39535).

Example:
  wipnote context-pack feat-55d39535
  wipnote context-pack feat-55d3`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runContextPack(cmd.Context(), args[0])
		},
	}
}

// runContextPack is the main entry point: resolves the ID, loads all data,
// and emits the briefing to stdout.
func runContextPack(ctx context.Context, rawID string) error {
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}

	fullID, err := workitem.ResolvePartialID(dir, rawID)
	if err != nil {
		return err
	}

	proj, err := workitem.Open(dir, "wipnote-cli")
	if err != nil {
		return fmt.Errorf("open project: %w", err)
	}
	defer proj.Close()

	node, err := resolveNode(proj, fullID)
	if err != nil {
		return err
	}

	// One git call gives both the track's recent commits (§6) and the files
	// they touched (§5).
	var trackArea *blame.TrackArea
	var commits []models.GitCommit
	if node.TrackID != "" {
		var files []blame.FileEntry
		commits, files = trackHistory(dir, trackFeatureIDs(proj, node.TrackID), contextPackHistoryScan)
		if len(files) > 0 {
			trackArea = &blame.TrackArea{TrackID: node.TrackID, TrackTitle: trackTitle(proj, node.TrackID), Files: files}
		}
		if len(commits) > contextPackCommitLimit {
			commits = commits[:contextPackCommitLimit]
		}
	}

	questions, err := openQuestionsForTrack(dir, proj, node.TrackID)
	if err != nil {
		questions = nil
	}

	repoRoot := paths.CodeRoot(filepath.Dir(dir))
	branch, _ := (packRepo{ctx, repoRoot}).git("", "branch", "--show-current")
	ahead, behind, _ := gitAheadBehind(repoRoot)

	fmt.Print(renderContextPack(node, branch, ahead, behind, trackArea, commits, questions, workLocation(ctx, repoRoot, dir, node)), savedDraftsSection(dir, node.ID))
	return nil
}

// resolveNode loads a node from the appropriate collection based on ID prefix.
func resolveNode(proj *workitem.Project, id string) (*models.Node, error) {
	switch {
	case strings.HasPrefix(id, "feat-"):
		return proj.Features.Collection.Get(id)
	case strings.HasPrefix(id, "bug-"):
		return proj.Bugs.Collection.Get(id)
	case strings.HasPrefix(id, "spk-"):
		return proj.Spikes.Collection.Get(id)
	default:
		return nil, fmt.Errorf("unsupported work item type for ID %q", id)
	}
}

// unansweredQuestion is a flat representation of a question that lacks an answer.
type unansweredQuestion struct {
	Source string // e.g. "plan pln-xxx" or "slice 2: My Slice"
	Text   string
}

// openQuestionsForTrack loads all plans whose TrackID matches and collects
// unanswered plan-level and slice-level questions.
func openQuestionsForTrack(wipnoteDir string, proj *workitem.Project, trackID string) ([]unansweredQuestion, error) {
	if trackID == "" {
		return nil, nil
	}
	plans, err := proj.Plans.Collection.List(workitem.WithTrackID(trackID))
	if err != nil {
		return nil, err
	}

	var out []unansweredQuestion
	for _, planNode := range plans {
		yamlPath := filepath.Join(wipnoteDir, "plans", planNode.ID+".yaml")
		py, err := planyaml.Load(yamlPath)
		if err != nil {
			continue
		}
		for _, q := range py.Questions {
			if q.Answer == nil {
				out = append(out, unansweredQuestion{
					Source: fmt.Sprintf("plan %s", planNode.ID),
					Text:   q.Text,
				})
			}
		}
		for _, sl := range py.Slices {
			for _, sq := range sl.Questions {
				if sq.Answer == "" {
					out = append(out, unansweredQuestion{
						Source: fmt.Sprintf("slice %d: %s", sl.Num, sl.Title),
						Text:   sq.Text,
					})
				}
			}
		}
	}
	return out, nil
}

// gitAheadBehind returns how many commits HEAD is ahead/behind origin/main.
func gitAheadBehind(repoRoot string) (ahead, behind int, err error) {
	return gitwatch.AheadBehind(context.Background(), gitwatch.ExecRunner{}, repoRoot, "origin/main")
}

// renderContextPack assembles the full briefing as a GFM string.
func renderContextPack(
	node *models.Node,
	branch string,
	ahead, behind int,
	trackArea *blame.TrackArea,
	commits []models.GitCommit,
	questions []unansweredQuestion,
	location ...string,
) string {
	var buf bytes.Buffer

	fmt.Fprintf(&buf, "# Context Pack: %s\n\n", node.ID)

	// Section 0: Act-first preamble (GH-#179). Agents whose brief opens with
	// reading and judgement can stall for many minutes without a single tool
	// call; a brief whose first instruction is a concrete command does not.
	buf.WriteString(renderActFirstPreamble(node))
	buf.WriteString(strings.Join(location, ""))
	notes, _ := node.ProgressNotes()
	buf.WriteString(notes.StateOfWork(0, nil) + "\n")

	// Section 1: Claim command
	fmt.Fprintln(&buf, "## 1. Claim Command")
	fmt.Fprintf(&buf, "\n```\nwipnote %s start %s\n```\n\n", node.Type, node.ID)

	// Section 2: Branch-sync state
	fmt.Fprintln(&buf, "## 2. Branch-Sync State")
	fmt.Fprintf(&buf, "\n- **Branch:** %s\n", branch)
	fmt.Fprintf(&buf, "- **Ahead origin/main:** %d\n", ahead)
	fmt.Fprintf(&buf, "- **Behind origin/main:** %d\n\n", behind)

	// Section 3: Work-item description + steps
	fmt.Fprintln(&buf, "## 3. Work Item Description")
	fmt.Fprintf(&buf, "\n**Title:** %s\n\n", node.Title)
	if node.Content != "" {
		fmt.Fprintln(&buf, node.Content)
		fmt.Fprintln(&buf)
	}
	if len(node.Steps) > 0 {
		fmt.Fprintf(&buf, "**Steps:**\n\n")
		for _, s := range node.Steps {
			check := " "
			if s.Completed {
				check = "x"
			}
			fmt.Fprintf(&buf, "- [%s] %s\n", check, s.Description)
		}
		fmt.Fprintln(&buf)
	}

	// Section 4: Code-Surface Helpers
	fmt.Fprintln(&buf, "## 4. Code-Surface Helpers")
	if node.TrackID == "" {
		fmt.Fprintln(&buf, "\n(no track attribution)")
	} else {
		fmt.Fprintln(&buf, "\nUse `wipnote blame <file>` to identify file owners.")
		fmt.Fprintf(&buf, "Use `wipnote code-areas --track %s` for the full file list.\n\n", node.TrackID)
	}

	// Section 5: File Paths with Package Qualifiers
	fmt.Fprintln(&buf, "## 5. File Paths with Package Qualifiers")
	if node.TrackID == "" || trackArea == nil {
		fmt.Fprintln(&buf, "\n(no track attribution)")
	} else {
		fmt.Fprintf(&buf, "\nTrack: **%s** (%s)\n\n", trackArea.TrackTitle, trackArea.TrackID)
		fmt.Fprintln(&buf, "| File | Package | Features | Touches |")
		fmt.Fprintln(&buf, "|------|---------|----------|---------|")
		files := trackArea.Files
		truncated := len(files) - contextPackFileLimit
		if truncated > 0 {
			files = files[:contextPackFileLimit]
		}
		for _, f := range files {
			pkg := goPackageQualifier(f.Path)
			pkgCol := pkg
			if pkgCol == "" {
				pkgCol = "—"
			}
			fmt.Fprintf(&buf, "| %s | %s | %d | %d |\n", f.Path, pkgCol, f.Features, f.Touches)
		}
		if truncated > 0 {
			fmt.Fprintf(&buf, "\n… and %d more files in this track (use `wipnote code-areas --track %s` to see all).\n", truncated, trackArea.TrackID)
		}
		fmt.Fprintln(&buf)
	}

	// Section 6: Recent same-track commits
	fmt.Fprintln(&buf, "## 6. Recent Same-Track Commits")
	if node.TrackID == "" {
		fmt.Fprintln(&buf, "\n(no track attribution)")
	} else if len(commits) == 0 {
		fmt.Fprintln(&buf, "\n(no commits yet)")
	} else {
		fmt.Fprintln(&buf, "")
		fmt.Fprintln(&buf, "| Hash | Feature | Timestamp | Message |")
		fmt.Fprintln(&buf, "|------|---------|-----------|---------|")
		for _, c := range commits {
			ts := c.Timestamp.UTC().Format("2006-01-02T15:04Z")
			hash := c.CommitHash
			if len(hash) > 8 {
				hash = hash[:8]
			}
			msg := strings.ReplaceAll(c.Message, "|", "\\|")
			if len(msg) > 72 {
				msg = msg[:72] + "…"
			}
			fmt.Fprintf(&buf, "| %s | %s | %s | %s |\n", hash, c.FeatureID, ts, msg)
		}
		fmt.Fprintln(&buf)
	}

	// Section 7: Open plan-slice questions
	fmt.Fprintln(&buf, "## 7. Open Plan-Slice Questions")
	if node.TrackID == "" {
		fmt.Fprintln(&buf, "\n(no track attribution)")
	} else if len(questions) == 0 {
		fmt.Fprintln(&buf, "\n(none)")
	} else {
		fmt.Fprintln(&buf, "")
		for _, q := range questions {
			fmt.Fprintf(&buf, "- **[%s]** %s\n", q.Source, q.Text)
		}
		fmt.Fprintln(&buf)
	}

	return buf.String()
}

// savedDraftsSection lists the item's newest saved scratch drafts by name and
// date, each with the command that prints it. It never holds draft content: a
// draft is unreviewed text, and the pack must stay small.
func savedDraftsSection(storeDir, itemID string) string {
	drafts, err := scratch.Drafts(storeDir, scratch.Filter{WorkItem: itemID})
	saved, _ := splitSaved(drafts)
	var buf strings.Builder
	fmt.Fprint(&buf, "## 8. Saved drafts\n\n")
	if err != nil {
		fmt.Fprint(&buf, "Some saved drafts cannot be read. Run `wipnote scratch list` for the reason.\n\n")
	}
	if len(saved) == 0 {
		return buf.String() + "(none)\n"
	}
	fmt.Fprint(&buf, "Unreviewed scratch files from earlier sessions. Each command prints one:\n\n")
	for _, d := range saved[:min(len(saved), contextPackDraftLimit)] {
		fmt.Fprintf(&buf, "- %s %s: `wipnote scratch show %s %s`\n",
			d.Modified().Format(time.DateOnly), printableName(d.Path), d.SessionID, shellArg(d.Path))
	}
	if more := len(saved) - contextPackDraftLimit; more > 0 {
		fmt.Fprintf(&buf, "\n… and %d more: `wipnote scratch list --work-item %s`\n", more, itemID)
	}
	return buf.String()
}

// contextPackProgressPath is where a dispatched agent keeps its running
// progress note. It sits under .wipnote/logs/, which the managed
// .wipnote/.gitignore already excludes, so the note is project-local and
// readable by the orchestrator (`cat`) without ever being committed.
func contextPackProgressPath(id string) string {
	return ".wipnote/logs/progress/" + id + ".md"
}

// renderActFirstPreamble emits the "do this before reading anything" block:
// claim the item, then create the progress note, both as literal commands, so
// the agent's first turn is a tool call rather than a plan (GH-#179).
func renderActFirstPreamble(node *models.Node) string {
	var buf bytes.Buffer
	progress := contextPackProgressPath(node.ID)
	fmt.Fprintln(&buf, "## 0. Act First — Before Reading Anything Else")
	fmt.Fprintln(&buf)
	fmt.Fprintln(&buf, "Run these as your FIRST tool calls, before reading any file or forming a plan:")
	fmt.Fprintf(&buf, "\n```\nwipnote %s start %s\nmkdir -p %s && printf '%%s started %s\\n' \"$(date -u +%%FT%%TZ)\" >> %s\n```\n\n",
		node.Type, node.ID, filepath.Dir(progress), node.ID, progress)
	fmt.Fprintln(&buf, "Then keep working in the same shape:")
	fmt.Fprintln(&buf)
	fmt.Fprintf(&buf, "- Append one line to `%s` after every unit of work (a file read that changed the plan, a file written, a test run). Partial progress must survive if you are stopped.\n", progress)
	fmt.Fprintln(&buf, "- Write deliverables incrementally — commit or write partial output as you go; never hold everything for one reveal at the end.")
	fmt.Fprintln(&buf, "- Prove the first thing end-to-end before scaling: one file, one test, one page — then the rest.")
	fmt.Fprintln(&buf)
	return buf.String()
}

// goPackageQualifier returns "package <dir>" for .go files; empty string otherwise.
// The package name is inferred from the immediate parent directory, matching Go
// convention (internal/foo/bar.go → "package foo"). Callers should render ""
// as "—" in table columns.
func goPackageQualifier(path string) string {
	if !strings.HasSuffix(path, ".go") {
		return ""
	}
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return "package main"
	}
	return "package " + filepath.Base(dir)
}
