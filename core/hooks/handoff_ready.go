package hooks

import (
	"fmt"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/runledger"
	"github.com/shakestzd/wipnote/core/usage"
)

type thresholdCheck struct {
	mode                usage.FreshMode
	level, threshold    int
	context             int64
	item, body, missing string
	measured            bool // context is what the transcript says
	oneHour             bool // the session writes to the 1-hour cache
}

// Check the same bounded text that Stop would save. No once marker guards reads.
func checkThreshold(event *CloudEvent, dir, session string) thresholdCheck {
	if !mainSessionTranscript(event) {
		return thresholdCheck{}
	}
	cfg := usage.LoadConfig(dir)
	if !switchAllowed(dir, session, cfg) {
		return thresholdCheck{}
	}
	tail, err := usage.Tail(event.TranscriptPath, usage.DefaultTailBudget)
	if err != nil || !tail.Found {
		return thresholdCheck{}
	}
	level := usage.HandoffLevel(tail.Context(), cfg.HandoffThresholds)
	if level < 0 {
		return thresholdCheck{context: tail.Context(), measured: true}
	}
	check := checkHandoff(dir, session, tail.Context())
	check.mode = cfg.FreshStart
	check.measured, check.oneHour = true, tail.OneHour
	check.level, check.threshold = level, cfg.HandoffThresholds[level]
	return check
}

// checkHandoff grades threshold and explicit switches. Cold status only prices
// a resume, and the cold guard saves a fallback brief without requesting a switch.
func checkHandoff(dir, session string, ctx int64) thresholdCheck {
	st := readResumeState(dir, session, "")
	runs, err := runledger.NewStore(usageStoreDir(dir)).SessionRecords(session)
	if err != nil {
		st.Diagnostics = append(st.Diagnostics, "session tasks: "+err.Error())
	}
	files, edited := sessionEdits(dir, session, handoffFileLimit)
	body := handoffBody(session, st.ID, renderResumeBrief(st), ctx, files)
	return thresholdCheck{context: ctx, item: st.ID, body: body,
		missing: handoffMissing(st, body, session, edited, runs)}
}

// Delegates and queued starts survive a switch. Only a running task tied
// to this session blocks it. A note cannot resolve a task or owner question.
func handoffMissing(st *resumeState, body, session string, edited time.Time, runs []runledger.Record) string {
	var missing []string
	for _, msg := range st.Diagnostics {
		missing = append(missing, "Repair the unreadable record and retry. "+msg)
	}
	if st.MovingTo != "" {
		missing = append(missing, "Retry the task move to "+st.MovingTo+" with wipnote task list.")
	}
	for _, run := range runs {
		if run.Session == session && run.Status == runledger.StatusRunning {
			id := run.TaskID
			if id == "" {
				id = run.ID
			}
			missing = append(missing, "Wait for session task "+id+".")
		}
	}

	items := st.History
	if st.ID != "" {
		items = append([]resumeItem{st.resumeItem}, items...)
	}
	missing = append(missing, missingActions(items, body, session, edited)...)
	if len(missing) == 0 {
		return ""
	}
	return "Handoff not ready. " + strings.Join(missing, "\n")
}

// Each open claim needs its own action. Without claims, one current action
// from this session on a listed item suffices. Ignore another owner's work.
func missingActions(items []resumeItem, body, session string, edited time.Time) []string {
	var missing []string
	claimed, current := false, false
	var clipped string
	target := ""
	for _, it := range items {
		if it.Owner != "" || it.Done {
			continue
		}
		if target == "" {
			target = it.ID
		}
		for _, q := range it.Questions {
			missing = append(missing, it.ID+" has an open owner question: "+q+" Ask the owner and record the answer with wipnote question answer.")
		}
		section := itemSection(body, it.ID)
		if !it.Claimed {
			if next, ok := currentAction(it, session, edited); ok {
				if fullAction(section, next) {
					current = true
				} else if section != "" {
					clipped = it.ID
				}
			}
			continue
		}
		claimed = true
		if section == "" {
			missing = append(missing, "Review the omitted item with wipnote context-pack "+it.ID+".")
		}
		if next, ok := currentAction(it, "", edited); !ok {
			missing = append(missing, actionLine(it.ID))
		} else if section != "" && !fullAction(section, next) {
			missing = append(missing, shortenAction(it.ID))
		}
	}
	if !claimed && !current {
		if clipped != "" {
			missing = append(missing, shortenAction(clipped))
		} else if target == "" {
			missing = append(missing, "Run wipnote wip to identify what this session touched. Start the relevant item and record its next action.")
		} else {
			missing = append(missing, actionLine(target))
		}
	}
	return missing
}

func shortenAction(id string) string {
	return "Shorten the next action to fit the brief. " + actionLine(id)
}

func actionLine(id string) string {
	return fmt.Sprintf("Record a short, current next action last, after any state note: wipnote note %s --kind next \"what to do next\"", id)
}

// The active action precedes its heading. History actions follow their
// heading inside the state list. A clipped item cannot borrow another note.
func itemSection(body, id string) string {
	if before, _, ok := strings.Cut(body, "\n"+resumeHeading+id); ok {
		return before
	}
	if before, _, ok := strings.Cut(body, titleSeparator+resumeHeading+id+"\n"); ok {
		return before[strings.LastIndex(before, "\n")+1:]
	}
	_, after, ok := strings.Cut(body, "\n"+id+titleSeparator)
	if !ok {
		return ""
	}
	heading, after, _ := strings.Cut(after, "\n")
	if strings.Contains(body, compactDetails) {
		return heading
	}
	var lines []string
	for line := range strings.SplitSeq(after, "\n") {
		if line != models.StateHeading && !strings.HasPrefix(line, models.NoteBullet) {
			break
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func currentAction(it resumeItem, session string, edited time.Time) (models.ProgressNote, bool) {
	var next models.ProgressNote
	for _, n := range it.Notes {
		if n.Kind == "next" {
			next = n
		}
		if n.Time.After(edited) {
			edited = n.Time
		}
	}
	// The item writer stamps UpdatedAt just after appending the note.
	// Compare those two clocks at the brief's displayed second precision.
	return next, strings.TrimSpace(next.Text) != "" && !next.Time.IsZero() &&
		(session == "" || session == next.SessionID) && !next.Time.Before(edited) &&
		next.Time.Unix() >= it.Changed.Unix()
}

func fullAction(section string, next models.ProgressNote) bool {
	_, line, _ := strings.Cut((models.ProgressNotes{next}).StateOfWork(1, nil), "\n")
	return section == oneLine(next.Text) || strings.Contains("\n"+section+"\n", "\n"+line)
}
