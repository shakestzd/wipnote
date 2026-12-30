package prfollow

import (
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// maxAttempts is how many workers one finding gets, whatever its version, before
// it waits for the person.
const maxAttempts = 3

// maxQuoted is how many characters of a review thread fit into a brief. The log
// of a failed check has a limit of its own: gitwatch keeps its end.
const maxQuoted = 8 << 10

// nearLines is how far apart two findings in one file are still one place. A
// fix moves the lines around it.
const nearLines = 20

// memory is what the follow did so far on one pull request.
type memory struct {
	pr      int
	entries []Entry
	// tried is how the last worker of a finding ended, by the finding's id. The
	// notes do not hold it, because it can quote other people.
	tried map[string]string
}

func newMemory(pr int, entries []Entry) memory {
	m := memory{pr: pr, tried: map[string]string{}}
	for _, e := range entries {
		if e.PR == pr {
			m.add(e)
		}
	}
	return m
}

func (m *memory) add(e Entry) { m.entries = append(m.entries, e) }

// last is the entry that ended this version of f: its Event is EventPushed,
// EventWrong, EventRefused or "".
func (m memory) last(f gitwatch.Finding) (end Entry) {
	asked := newEntry(m.pr, "", f)
	for _, e := range m.entries {
		if e.Event != EventAttempt && e.Event != EventCandidate && e.ID == asked.ID && e.Version == asked.Version {
			end = e
		}
	}
	return end
}

// attempts counts the workers f already got, in all its versions.
func (m memory) attempts(f gitwatch.Finding) int {
	key, n := newEntry(m.pr, "", f), 0
	for _, e := range m.entries {
		if e.Event == EventAttempt && e.ID == key.ID {
			n++
		}
	}
	return n
}

// undelivered are the candidate entries whose push is not recorded.
func (m memory) undelivered() (open []Entry) {
	for _, e := range m.entries {
		open = slices.DeleteFunc(open, func(o Entry) bool { return o.Commit == e.Commit })
		if e.Event == EventCandidate {
			open = append(open, e)
		}
	}
	return open
}

// unpushed is the candidate entry of f whose push is not recorded, or an empty
// one. After a later entry about f, a follow already went on from it.
func (m memory) unpushed(f gitwatch.Finding) (last Entry) {
	asked := newEntry(m.pr, "", f)
	for _, e := range m.entries {
		if e.ID == asked.ID {
			last = e
		}
	}
	if last.Event != EventCandidate {
		return Entry{}
	}
	return last
}

// rounds counts the fixes already pushed at the place of f.
func (m memory) rounds(f gitwatch.Finding) int {
	key, n := newEntry(m.pr, "", f), 0
	for _, e := range m.entries {
		if e.Event == EventPushed && samePlace(e, key) {
			n++
		}
	}
	return n
}

func samePlace(a, b Entry) bool {
	if a.Path == "" || b.Path == "" {
		return a.ID == b.ID
	}
	return a.Path == b.Path && max(a.Line-b.Line, b.Line-a.Line) <= nearLines
}

// move is what the follow does next.
type move int

const (
	moveWait   move = iota // look again later
	moveWork               // send decision.finding to a worker
	moveReady              // nothing is open
	movePerson             // all that is open waits for the person
)

type decision struct {
	move    move
	finding gitwatch.Finding
	waiting []string // what waits for the person, one line each
}

// decide picks the next move for an open pull request. It is a pure function:
// settled says that no more checks are expected to register.
func decide(pr PullRequest, findings []gitwatch.Finding, m memory, settled bool) decision {
	var d decision
	for _, f := range findings {
		why := m.waitsFor(f)
		if why == "" {
			return decision{move: moveWork, finding: f}
		}
		d.waiting = append(d.waiting, oneLine(f.Title)+": "+why)
	}
	switch {
	case !pr.Complete || pr.Pending > 0 || !settled:
		d.move = moveWait
	case len(findings) == 0:
		d.move = moveReady
	default:
		d.move = movePerson
	}
	return d
}

// waitsFor says why f waits for the person and what was tried, or "" when a
// worker may take it.
func (m memory) waitsFor(f gitwatch.Finding) string {
	why := m.rule(f)
	if tried := m.tried[f.ID]; why != "" && tried != "" {
		why += ". The last worker: " + oneLine(tried)
	}
	return why
}

func (m memory) rule(f gitwatch.Finding) string {
	switch end := m.last(f); {
	case f.Kind == gitwatch.FindingConflict:
		return "no worker takes the base branch in, because that can lose work, so you do it"
	case !f.Trusted:
		return "nobody with write access asked for this, so you decide"
	case f.Kind == gitwatch.FindingThread && utf8.RuneCountInString(f.Text) > maxQuoted:
		return "the thread is too long for a worker's brief, and a part could mislead, so you do it"
	case end.Event == EventPushed:
		return "a fix was pushed as " + short(end.Commit) + "; look whether the branch still has it, and resolve the thread if you agree"
	case end.Event == EventWrong:
		return "the worker says the finding is wrong, so you decide"
	case end.Event == EventRefused:
		return "the worker's fix may not be pushed, so you decide"
	case m.attempts(f) >= maxAttempts:
		return fmt.Sprintf("%d attempts did not fix it", maxAttempts)
	}
	return ""
}
