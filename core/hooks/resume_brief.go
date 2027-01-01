package hooks

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/graph"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/question"
)

// resumeBriefMaxChars is the ceiling for the resume brief. SessionStart context
// is capped well above this (core/hooks/context_budget.go); the brief stays
// small so it re-orients an agent without crowding the fresh summary.
const resumeBriefMaxChars = 2500

type resumeState struct {
	resumeItem
	History []resumeItem
	Tasks   []resumeStep
}

type resumeItem struct {
	Touched   time.Time
	Done      bool
	ID        string
	Title     string
	Why       string
	DoneWhen  string
	Steps     []resumeStep
	Questions []string
	Notes     models.ProgressNotes
}

type resumeStep struct {
	Text string
	Done bool
}

// nextOpenStep is the first step not yet done, or "".
func (s *resumeState) nextOpenStep() string {
	for _, st := range s.Steps {
		if !st.Done {
			return st.Text
		}
	}
	return ""
}

// A handover may already know which claim will move to the new session.
func loadResumeState(projectDir, sessionID, item string) *resumeState {
	st := &resumeState{}
	if projectDir == "" || sessionID == "" {
		return st
	}
	if item == "" {
		item = canonicalFamilyActiveWorkItem(projectDir, sessionID)
	}
	dir := filepath.Join(projectDir, ".wipnote")
	if item != "" {
		st.resumeItem = resumeItemOf(item, canonicalWorkItemNode(projectDir, item))
	} else {
		st.History = resumeHistory(dir, sessionID)
	}
	family := agent.SessionFamilyFor(projectDir, sessionID)
	if family == "" {
		family = sessionID
	}
	// Reading through the task command can finish a pending transfer.
	if tasks, err := htmlparse.ParseFile(filepath.Join(dir, "tasks", paths.FamilyTaskID(family)+".html")); err == nil {
		for _, step := range tasks.Steps {
			if !step.Completed {
				st.Tasks = append(st.Tasks, resumeStep{Text: oneLine(step.Description)})
			}
		}
	}
	return st
}

// A note can be the only evidence of work. Read the canonical items only
// when there is no active claim, and never assign a historical item.
func resumeHistory(dir, sessionID string) []resumeItem {
	touched := map[string]time.Time{}
	rows, _ := claimledger.NewStore(dir).ReadAll()
	for _, e := range rows {
		if e.SessionID == sessionID && e.StartedAt.After(touched[e.WorkItemID]) {
			touched[e.WorkItemID] = e.StartedAt
		}
	}
	var history []resumeItem
	for _, kind := range workItemKinds {
		nodes, _ := graph.LoadDir(filepath.Join(dir, kind.dir))
		for _, node := range nodes {
			at, found := touched[node.ID]
			notes, _ := node.ProgressNotes()
			for _, note := range notes {
				if note.SessionID == sessionID && (!found || note.Time.After(at)) {
					at, found = note.Time, true
				}
			}
			if !found {
				continue
			}
			it := resumeItemOf(node.ID, node)
			it.Touched = at
			history = append(history, it)
		}
	}
	sort.Slice(history, func(i, j int) bool {
		if history[i].Touched.Equal(history[j].Touched) {
			return history[i].ID < history[j].ID
		}
		return history[i].Touched.After(history[j].Touched)
	})
	return history
}

func resumeItemOf(id string, node *models.Node) resumeItem {
	st := resumeItem{ID: id}
	if node == nil {
		return st
	}
	st.Done = node.Status == models.StatusDone
	st.Title = node.Title
	st.Notes, _ = node.ProgressNotes()
	st.Why = contentSection(node.Content, "why")
	st.DoneWhen = contentSection(node.Content, "acceptance criteria", "done when", "done-when")
	for _, s := range node.Steps {
		st.Steps = append(st.Steps, resumeStep{Text: oneLine(s.Description), Done: s.Completed})
	}
	for _, q := range question.FromNode(node) {
		if q.IsOpen() {
			st.Questions = append(st.Questions, oneLine(q.Text))
		}
	}
	return st
}

// BuildResumeBrief keeps current work or session history under the context cap.
func BuildResumeBrief(projectDir, sessionID string) string {
	return renderResumeBrief(loadResumeState(projectDir, sessionID, ""))
}

// briefLimits are the per-part ceilings renderResumeBrief shrinks until the
// brief fits.
type briefLimits struct {
	text, steps, questions int
}

// renderResumeBrief renders st, tightening the per-part limits until the
// result fits the ceiling. The id, the next step and the pointer to the full
// brief are never dropped.
func renderResumeBrief(st *resumeState) string {
	limits := briefLimits{text: 400, steps: 14, questions: 5}
	for {
		out := renderBriefWith(st, limits)
		if len(out) < resumeBriefMaxChars || limits.text <= 40 {
			if len(out) >= resumeBriefMaxChars {
				out = clip(out, resumeBriefMaxChars-1)
			}
			return out
		}
		limits = briefLimits{text: limits.text * 2 / 3, steps: max(limits.steps-2, 3), questions: max(limits.questions-1, 1)}
	}
}

func renderBriefWith(st *resumeState, l briefLimits) string {
	var b strings.Builder
	if len(st.Tasks) > 0 {
		writeBriefSteps(&b, st.Tasks, l, "Unfinished family tasks")
	}
	if st.ID == "" {
		writeResumeHistory(&b, st.History, l)
		return b.String()
	}
	head := "# Resume: " + st.ID
	if st.Title != "" {
		head += " — " + clip(st.Title, 120)
	}
	b.WriteString(head + "\n")
	b.WriteString("Your context was compacted. Keep working on this item; this is your current assignment.\n")
	b.WriteString("\n" + st.Notes.StateOfWork(12, func(s string) string { return clip(s, l.text) }))
	if st.Why != "" {
		fmt.Fprintf(&b, "\n**Why:** %s\n", clip(st.Why, l.text))
	}
	if st.DoneWhen != "" {
		fmt.Fprintf(&b, "\n**Done when:** %s\n", clip(st.DoneWhen, l.text))
	}
	writeBriefSteps(&b, st.Steps, l, "Steps")
	if len(st.Questions) > 0 {
		b.WriteString("\n**Open questions:**\n")
		for i, q := range st.Questions {
			if i == l.questions {
				fmt.Fprintf(&b, "- … %d more\n", len(st.Questions)-i)
				break
			}
			fmt.Fprintf(&b, "- %s\n", clip(q, l.text/2))
		}
	}
	if next := st.nextOpenStep(); next != "" {
		fmt.Fprintf(&b, "\nNext step: %s\n", clip(next, l.text/2))
	}
	fmt.Fprintf(&b, "\nRun `wipnote context-pack %s` for the full brief.", st.ID)
	return b.String()
}

func writeResumeHistory(b *strings.Builder, history []resumeItem, l briefLimits) {
	for _, it := range history {
		fmt.Fprintf(b, "\n%s — %s", it.ID, clip(oneLine(it.Title), 120))
		if it.Done {
			b.WriteString(" (done)\n")
			continue
		}
		b.WriteString("\n" + it.Notes.StateOfWork(2, func(s string) string { return clip(s, l.text) }))
		var open []resumeStep
		for _, step := range it.Steps {
			if !step.Done {
				open = append(open, step)
			}
		}
		writeBriefSteps(b, open, l, "Open steps")
	}
}

// writeBriefSteps lists the steps, keeping every open step ahead of finished
// ones when the limit bites, and says how many it left out.
func writeBriefSteps(b *strings.Builder, steps []resumeStep, l briefLimits, heading string) {
	if len(steps) == 0 {
		return
	}
	fmt.Fprintf(b, "\n**%s:**\n", heading)
	shown, omitted := 0, 0
	for _, wantDone := range []bool{false, true} {
		for _, s := range steps {
			if s.Done != wantDone {
				continue
			}
			if shown >= l.steps {
				omitted++
				continue
			}
			mark := " "
			if s.Done {
				mark = "x"
			}
			fmt.Fprintf(b, "- [%s] %s\n", mark, clip(s.Text, l.text/3))
			shown++
		}
	}
	if omitted > 0 {
		fmt.Fprintf(b, "- … %d more steps\n", omitted)
	}
}

// contentSection returns the text under the first heading in content that
// matches one of names (case-insensitive, optional leading #s and trailing
// colon), up to the next heading, collapsed to one line. Work item content is
// plain text with "Why" and "Acceptance Criteria" headings.
func contentSection(content string, names ...string) string {
	var body []string
	in := false
	for line := range strings.SplitSeq(content, "\n") {
		if name, isHeading := headingName(line); isHeading {
			if in {
				break
			}
			for _, n := range names {
				if name == n {
					in = true
				}
			}
			continue
		}
		if in {
			body = append(body, line)
		}
	}
	return oneLine(strings.Join(body, " "))
}

// briefHeadings are the plain-text headings work item content uses.
var briefHeadings = map[string]bool{
	"why": true, "acceptance criteria": true, "done when": true, "done-when": true,
	"description": true, "steps": true, "notes": true, "context": true,
}

// headingName reports whether line is a content heading and its lower-case name.
func headingName(line string) (string, bool) {
	t := strings.TrimSpace(line)
	hashed := strings.HasPrefix(t, "#")
	name := strings.ToLower(strings.TrimRight(strings.TrimLeft(t, "# "), ": "))
	return name, hashed || briefHeadings[name]
}

// oneLine collapses all whitespace runs to single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// clip shortens s to at most n bytes of whole runes, ending in an ellipsis
// when it cut anything.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return ""
	}
	cut := n - len("…")
	for cut > 0 && !isRuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], " ") + "…"
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
