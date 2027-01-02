package hooks

import (
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// The hooks record what happens to each threshold event. core/usage says what
// an event is and what its records mean.

const (
	heldReason  = "the prompt waits for the switch"
	keptReason  = "wipnote usage keep"
	belowReason = "the context fell below the threshold"
)

// noteThreshold brings the log in step with one check of a session: it closes
// the events the context fell below, opens the one it reached, and says when
// the handoff is not ready.
func noteThreshold(dir, sid string, c thresholdCheck, now time.Time) {
	if !c.measured {
		return
	}
	store := usageStoreDir(dir)
	log := readThresholdLog(store, sid)
	for _, open := range usage.OpenThresholds(log, sid) {
		if c.context < int64(open.Threshold) {
			recordThreshold(store, log, open.With(usage.OutcomeBelow, belowReason, now))
		}
	}
	if c.threshold == 0 {
		return
	}
	event, open := usage.CurrentThreshold(log, sid, c.threshold)
	if !open {
		event.Root, event.Context = os.Getenv(DelegateRunEnv) == "", c.context
		recordThreshold(store, log, event.With(usage.OutcomeReached, "", now))
	}
	if c.missing != "" {
		recordThreshold(store, log, event.With(usage.OutcomeNotReady, c.missing, now))
	}
}

// openEvent is the id of the highest threshold event that is open in session
// sid, or "".
func openEvent(dir, sid string) string {
	open := usage.OpenThresholds(readThresholdLog(usageStoreDir(dir), sid), sid)
	if len(open) == 0 {
		return ""
	}
	return open[len(open)-1].Event
}

// noteOutcome records what became of event. Work that belongs to no threshold
// event has no id and is not recorded.
func noteOutcome(dir, sid, event string, o usage.Outcome, reason string, now time.Time) {
	if event == "" {
		return
	}
	store := usageStoreDir(dir)
	log := readThresholdLog(store, sid)
	for _, r := range log {
		if r.Event == event {
			recordThreshold(store, log, r.With(o, reason, now))
			return
		}
	}
}

// recordThreshold writes r unless the event's last record says the same. A
// hook never fails because its record could not be written.
func recordThreshold(store string, log []usage.ThresholdRecord, r usage.ThresholdRecord) {
	for i := len(log) - 1; i >= 0; i-- {
		if log[i].Event != r.Event {
			continue
		}
		if log[i].Outcome == r.Outcome && log[i].Reason == r.Reason {
			return
		}
		break
	}
	if err := usage.AppendThreshold(store, r); err != nil {
		LogError("threshold-event", r.Session, usage.ThresholdsPath(store)+": "+err.Error())
	}
}

func readThresholdLog(store, sid string) []usage.ThresholdRecord {
	log, bad := usage.ReadThresholds(store)
	logUnreadable("threshold-event", sid, bad)
	return log
}

func logUnreadable(handler, sid string, bad []usage.Unreadable) {
	for _, u := range bad {
		LogError(handler, sid, u.String())
	}
}
