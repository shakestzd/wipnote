package usage

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"
)

// A threshold event is one crossing: it opens when a check first finds a
// session's context at or over a configured threshold, and closes when a later
// check finds the context below it. Every retry, held prompt and handoff in
// between carries the id of that event, so each crossing counts once.

// Outcome is one step of a threshold event.
type Outcome string

const (
	OutcomeReached  Outcome = "reached"   // opens the event; nothing else happened yet
	OutcomeNotReady Outcome = "not_ready" // the handoff missed something
	OutcomeFailed   Outcome = "failed"    // the handoff could not be written
	OutcomeReady    Outcome = "ready"     // a handoff was written (handoffs log)
	OutcomeHeld     Outcome = "held"      // a prompt waits for the switch
	OutcomeReturned Outcome = "returned"  // that prompt went back to the person
	OutcomeKept     Outcome = "kept"      // the person kept the session
	OutcomeTaken    Outcome = "taken"     // a later session took the handoff (handoffs log)
	OutcomeBelow    Outcome = "below"     // closes the event; it is no result of its own
)

// Outcomes lists every result an event can end with, from the last step to
// the first. Steps with the same rank replace each other: the latest counts.
var Outcomes = []Outcome{OutcomeTaken, OutcomeKept, OutcomeReturned, OutcomeHeld, OutcomeReady, OutcomeFailed, OutcomeNotReady, OutcomeReached}

func (o Outcome) rank() int {
	switch o {
	case OutcomeTaken:
		return 4
	case OutcomeKept:
		return 3
	case OutcomeHeld, OutcomeReturned:
		return 2
	case OutcomeReady, OutcomeNotReady, OutcomeFailed:
		return 1
	}
	return 0
}

// ThresholdRecord is one line of usage/thresholds.jsonl.
type ThresholdRecord struct {
	Event     string    `json:"event"`
	Time      time.Time `json:"ts"`
	Session   string    `json:"session"`
	Threshold int       `json:"threshold"`
	Ordinal   int       `json:"ordinal"`
	Root      bool      `json:"root"`              // one input to delegates.isRoot, not the final decision
	Context   int64     `json:"context,omitempty"` // when the event opened
	Outcome   Outcome   `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
}

// EventID is the one id of a session's ordinal-th crossing of threshold.
func EventID(session string, threshold, ordinal int) string {
	return fmt.Sprintf("%s:%d:%d", session, threshold, ordinal)
}

// With is a later record of the same event.
func (r ThresholdRecord) With(o Outcome, reason string, at time.Time) ThresholdRecord {
	r.Outcome, r.Reason, r.Time = o, reason, at.UTC()
	return r
}

// HandoffRecord is one line of usage/handoffs.jsonl: a handoff written, or
// (Consumed set) one picked up by a later session.
type HandoffRecord struct {
	// SwitchID links records for people tracing a session switch.
	SwitchID string `json:"switch_id,omitempty"`
	// Event is the threshold event the handoff belongs to, if any.
	Event    string    `json:"event,omitempty"`
	Time     time.Time `json:"ts"`
	Session  string    `json:"session"`
	Family   string    `json:"family,omitempty"`
	Item     string    `json:"item,omitempty"`
	Path     string    `json:"path"`
	Context  int64     `json:"context,omitempty"`
	Consumed string    `json:"consumed_by,omitempty"`
	// Fresh: written because a fresh start was asked for, so the session after
	// the /clear also takes the work item claim.
	Fresh bool `json:"fresh_start,omitempty"`
}

// ThresholdsPath is the store's log of threshold events.
func ThresholdsPath(storeDir string) string {
	return filepath.Join(storeDir, "usage", "thresholds.jsonl")
}

// HandoffsPath is the store's log of handoffs written and taken.
func HandoffsPath(storeDir string) string { return filepath.Join(storeDir, "usage", "handoffs.jsonl") }

// AppendThreshold adds r to the log.
func AppendThreshold(storeDir string, r ThresholdRecord) error {
	return appendRecord(ThresholdsPath(storeDir), r)
}

// ReadThresholds returns the log in the order it was written.
func ReadThresholds(storeDir string) ([]ThresholdRecord, []Unreadable) {
	return readRecords(ThresholdsPath(storeDir), func(r ThresholdRecord) error {
		if r.Event == "" || r.Event != EventID(r.Session, r.Threshold, r.Ordinal) {
			return errors.New("the event id does not match its record")
		}
		return nil
	})
}

// ReadHandoffs returns the log in the order it was written.
func ReadHandoffs(storeDir string) ([]HandoffRecord, []Unreadable) {
	return readRecords(HandoffsPath(storeDir), func(r HandoffRecord) error {
		if r.Session == "" {
			return errors.New("no session id")
		}
		return nil
	})
}

// CurrentThreshold returns the record that opened session's event at threshold
// while that event is open. Otherwise it returns the next event, yet to open.
func CurrentThreshold(log []ThresholdRecord, session string, threshold int) (ThresholdRecord, bool) {
	var last ThresholdRecord
	open := false
	for _, r := range log {
		if r.Session != session || r.Threshold != threshold {
			continue
		}
		switch r.Outcome {
		case OutcomeReached:
			last, open = r, true
		case OutcomeBelow:
			open = false
		}
	}
	if open {
		return last, true
	}
	n := last.Ordinal + 1
	return ThresholdRecord{Event: EventID(session, threshold, n), Session: session, Threshold: threshold, Ordinal: n}, false
}

// OpenThresholds returns the opening records of session's open events, the
// highest threshold last.
func OpenThresholds(log []ThresholdRecord, session string) []ThresholdRecord {
	var open []ThresholdRecord
	seen := map[int]bool{}
	for _, r := range log {
		if r.Session != session || seen[r.Threshold] {
			continue
		}
		seen[r.Threshold] = true
		if cur, ok := CurrentThreshold(log, session, r.Threshold); ok {
			open = append(open, cur)
		}
	}
	slices.SortFunc(open, func(a, b ThresholdRecord) int { return a.Threshold - b.Threshold })
	return open
}

// ThresholdEvent is one event with everything recorded about it.
type ThresholdEvent struct {
	ThresholdRecord      // the opening record, with the final Outcome and Reason
	Ready           bool // a handoff was written for it
	Taken           bool // a later session took that handoff
}

// ThresholdEvents joins both logs by event id. An event's outcome is the
// furthest step it got to.
func ThresholdEvents(log []ThresholdRecord, handoffs []HandoffRecord) []ThresholdEvent {
	var events []ThresholdEvent
	at := map[string]int{}
	for _, r := range log {
		if _, ok := at[r.Event]; !ok && r.Outcome == OutcomeReached {
			at[r.Event] = len(events)
			events = append(events, ThresholdEvent{ThresholdRecord: r})
		}
	}
	steps := slices.Clone(log)
	for _, h := range handoffs {
		steps = append(steps, h.step())
	}
	slices.SortStableFunc(steps, func(a, b ThresholdRecord) int { return a.Time.Compare(b.Time) })
	for _, s := range steps {
		if i, ok := at[s.Event]; ok {
			events[i].apply(s)
		}
	}
	return events
}

// step is what h means for its event.
func (h HandoffRecord) step() ThresholdRecord {
	s := ThresholdRecord{Event: h.Event, Time: h.Time, Outcome: OutcomeReady, Reason: "handoff saved"}
	if h.Consumed != "" {
		s.Outcome, s.Reason = OutcomeTaken, "session "+h.Consumed+" took the handoff"
	}
	return s
}

func (e *ThresholdEvent) apply(s ThresholdRecord) {
	e.Ready = e.Ready || s.Outcome == OutcomeReady
	e.Taken = e.Taken || s.Outcome == OutcomeTaken
	if s.Outcome != OutcomeBelow && s.Outcome.rank() >= e.Outcome.rank() {
		e.Outcome, e.Reason = s.Outcome, s.Reason
	}
}
