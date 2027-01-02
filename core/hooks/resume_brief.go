package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/question"
)

// resumeBriefMaxChars is the ceiling for the resume brief. SessionStart context
// is capped well above this (core/hooks/context_budget.go); the brief stays
// small so it re-orients an agent without crowding the fresh summary.
const resumeBriefMaxChars = 2500

// itemSection reads these delimiters to keep each action with its item.
const resumeHeading = "# Resume: "
const titleSeparator = " — "

type resumeState struct {
	resumeItem
	MovingTo    string
	Workers     []resumeWorker
	Diagnostics []string
	History     []resumeItem
	Tasks       []resumeStep
}

type resumeItem struct {
	Claimed   bool
	Changed   time.Time
	Owner     string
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
	st := readResumeState(projectDir, sessionID, item)
	for _, msg := range st.Diagnostics {
		debugLog(projectDir, "[resume] session %s reading %s", sessionID, msg)
	}
	return st
}

func readResumeState(projectDir, sessionID, item string) *resumeState {
	if item == "" && projectDir != "" && sessionID != "" {
		item = canonicalFamilyActiveWorkItem(projectDir, sessionID)
	}
	return readAssignment(projectDir, sessionID, item)
}

func readAssignment(projectDir, sessionID, item string) *resumeState {
	st := &resumeState{}
	if projectDir == "" || sessionID == "" {
		return st
	}

	dir := filepath.Join(projectDir, ".wipnote")
	reader := resumeReader{dir, sessionID, st}
	if item != "" {
		st.resumeItem = reader.activeItem(item, canonicalWorkItemNode(projectDir, item))
	}
	reader.history()
	reader.workers()
	family := agent.SessionFamilyFor(projectDir, sessionID)
	if family == "" {
		family = sessionID
	}
	// Reading through the task command can finish a pending transfer.
	if tasks, err := htmlparse.ParseFile(filepath.Join(dir, "tasks", paths.FamilyTaskID(family)+".html")); err == nil {
		st.MovingTo, _ = tasks.Properties["task-destination"].(string)
		st.Tasks = openResumeSteps(tasks)
	} else if !errors.Is(err, os.ErrNotExist) {
		reader.failed("family tasks", err)
	}
	return st
}

func (r resumeReader) activeItem(id string, node *models.Node) resumeItem {
	st := resumeItem{ID: id, Claimed: true}
	if node == nil {
		r.failed(id, errors.New("active item missing or unreadable"))
		return st
	}
	st.Changed = node.UpdatedAt
	st.Done = node.Status == models.StatusDone
	st.Title = node.Title
	var err error
	st.Notes, err = node.ProgressNotes()
	if err != nil {
		r.failed(id, err)
	}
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
	// Readiness requires the full action even when the brief shrinks this byte limit.
	limits := briefLimits{text: 400, steps: 14, questions: 5}
	for {
		out := renderBriefWith(st, limits)
		if len(out) < resumeBriefMaxChars || limits.text <= 40 {
			var b strings.Builder
			b.WriteString(out)
			writeResumeHistory(&b, st.History, limits)
			if b.Len() >= resumeBriefMaxChars && len(st.History) > 0 {
				return compactActions(st)
			}
			return clip(b.String(), resumeBriefMaxChars-1)
		}
		limits = briefLimits{text: limits.text * 2 / 3, steps: max(limits.steps-2, 3), questions: max(limits.questions-1, 1)}
	}
}

const compactDetails = "For details run `wipnote context-pack <id>`."

// Reserve every open action first. If those lines alone exceed the normal
// budget, omit optional context and keep the complete action list.
func compactActions(st *resumeState) string {
	var b, open, done, extra strings.Builder
	b.WriteString(compactDetails + "\n")
	if st.ID != "" {
		fmt.Fprintf(&b, "%s%s%s%s\n", itemAction(st.resumeItem), titleSeparator, resumeHeading, st.ID)
	}
	for _, it := range st.History {
		if it.Done {
			fmt.Fprintf(&done, "%s — (done)\n", it.ID)
			continue
		}
		fmt.Fprintf(&open, "%s — %s\n", it.ID, itemAction(it))
	}
	budget := resumeBriefMaxChars - 1 - b.Len() - open.Len()
	for _, w := range st.Workers {
		if extra.Len() >= budget {
			break
		}
		fmt.Fprintf(&extra, "%s %s (%s)\n", w.State, clip(oneLine(w.Name), 60), w.Item)
	}
	writeBriefSteps(&extra, st.Tasks, briefLimits{text: 60, steps: 3}, "Unfinished family tasks")
	if extra.Len() <= budget {
		b.WriteString(extra.String())
	}
	b.WriteString(open.String())
	if left := resumeBriefMaxChars - 1 - b.Len(); left > 0 {
		b.WriteString(clip(done.String(), left))
	}
	return b.String()
}

func itemAction(it resumeItem) string {
	for i := len(it.Notes) - 1; i >= 0; i-- {
		if it.Notes[i].Kind == "next" {
			return oneLine(it.Notes[i].Text)
		}
	}
	for _, step := range it.Steps {
		if !step.Done {
			return oneLine(step.Text)
		}
	}
	return "Review item"
}

func renderBriefWith(st *resumeState, l briefLimits) string {
	var b strings.Builder
	if len(st.Diagnostics) > 0 {
		b.WriteString("Some records could not be read. This list may be incomplete.\n")
	}
	if st.ID != "" {
		writeActiveBrief(&b, st, l)
	}
	for _, worker := range st.Workers {
		fmt.Fprintf(&b, "\n- %s: %s (%s)", worker.State, clip(oneLine(worker.Name), 100), worker.Item)
	}
	writeBriefSteps(&b, st.Tasks, l, "Unfinished family tasks")
	return b.String()
}

func writeActiveBrief(b *strings.Builder, st *resumeState, l briefLimits) {
	notes := st.Notes.Visible()
	lines := 12
	for i, n := range notes {
		if n.Kind == "next" {
			next := (models.ProgressNotes{n}).StateOfWork(1, func(s string) string { return clip(s, l.text) })
			_, line, _ := strings.Cut(next, "\n")
			b.WriteString(line)
			lines--
			notes = append(notes[:i], notes[i+1:]...)
			break
		}
	}
	head := resumeHeading + st.ID
	if st.Title != "" {
		head += titleSeparator + clip(st.Title, 120)
	}
	b.WriteString(head + "\n")
	b.WriteString("Your context was compacted. Keep working on this item; this is your current assignment.\n")
	if len(notes) > 0 || len(st.Notes) == 0 {
		b.WriteString("\n" + notes.StateOfWork(lines, func(s string) string { return clip(s, l.text) }))
	}
	if st.Why != "" {
		fmt.Fprintf(b, "\n**Why:** %s\n", clip(st.Why, l.text))
	}
	if st.DoneWhen != "" {
		fmt.Fprintf(b, "\n**Done when:** %s\n", clip(st.DoneWhen, l.text))
	}
	writeBriefSteps(b, st.Steps, l, "Steps")
	if len(st.Questions) > 0 {
		b.WriteString("\n**Open questions:**\n")
		for i, q := range st.Questions {
			if i == l.questions {
				fmt.Fprintf(b, "- … %d more\n", len(st.Questions)-i)
				break
			}
			fmt.Fprintf(b, "- %s\n", clip(q, l.text/2))
		}
	}
	if next := st.nextOpenStep(); next != "" {
		fmt.Fprintf(b, "\nNext step: %s\n", clip(next, l.text/2))
	}
	fmt.Fprintf(b, "\nRun `wipnote context-pack %s` for the full brief.", st.ID)
}

func writeResumeHistory(b *strings.Builder, history []resumeItem, l briefLimits) {
	for _, it := range history {
		if b.Len() >= resumeBriefMaxChars {
			return
		}
		fmt.Fprintf(b, "\n%s%s%s", it.ID, titleSeparator, clip(oneLine(it.Title), 120))
		if it.Done {
			b.WriteString(" (done)\n")
			continue
		}
		if it.Owner != "" {
			fmt.Fprintf(b, " (held by session %s)", oneLine(it.Owner))
		}
		b.WriteString("\n" + it.Notes.StateOfWork(2, func(s string) string { return clip(s, l.text) }))
		writeBriefSteps(b, it.Steps, l, "Open steps")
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
	if n < len("…") {
		return ""
	}
	cut := n - len("…")
	for cut > 0 && !isRuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], " ") + "…"
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
