package runstore

// Values of Event.Origin (core/hooks delegate_origin.go writes them).
const (
	OriginWorker = "worker"
	OriginNested = "nested"
)

// Worker is what the run folder says about its worker.
type Worker struct {
	Session string // the pinned session id of a one-shot run, else ""
	Harness string
}

// WorkerEvents is the one rule for which events of a run belong to its
// worker. A session that the worker's tool call starts inherits the
// run environment and writes into the same folder. It returns the worker's
// events and the ids of the sessions that are not the worker's.
//
// The origin a hook recorded decides. An event without one belongs to the
// worker when its session does: the pinned or first one, and each new session
// that took over from it (takesOver).
func WorkerEvents(evs []Event, w Worker) (own []Event, foreign map[string]bool) {
	r := ownership{claude: w.Harness == "claude", owned: map[string]bool{}, foreign: map[string]bool{}, calls: OpenCalls{}}
	if w.Session != "" {
		r.owned[w.Session] = true
	}
	for _, ev := range evs {
		if !r.owns(ev) {
			r.foreign[ev.SID] = true
			continue
		}
		r.track(ev)
		own = append(own, ev)
	}
	for sid := range r.owned {
		delete(r.foreign, sid)
	}
	return own, r.foreign
}

// ownership is what WorkerEvents knows after the events so far.
type ownership struct {
	claude         bool
	owned, foreign map[string]bool
	calls          OpenCalls // the worker's; one in the background can start a session too
	running        bool      // the worker's turn runs
	left           bool      // the worker's session ended by /clear or /resume
}

func (r *ownership) owns(ev Event) bool {
	switch {
	case ev.Origin == OriginNested:
		return false
	case ev.Origin == OriginWorker, ev.SID == "", r.owned[ev.SID], len(r.owned) == 0:
		return true
	}
	return ev.Kind == KindSessionStart && r.takesOver(ev.SID)
}

// takesOver judges a new session with no recorded origin. Claude ends the old
// session with "clear" or "resume" first. Codex and agy give no such sign, so
// there only an open tool call of the worker, which a nested session needs,
// speaks against the new one. When nothing does, the worker moved on: taking
// its new session for a nested one would leave it stuck.
func (r *ownership) takesOver(sid string) bool {
	if r.left {
		return true
	}
	return !r.foreign[sid] && len(r.calls) == 0 && !(r.claude && r.running)
}

// track takes in one of the worker's own events.
func (r *ownership) track(ev Event) {
	if ev.SID != "" && !r.owned[ev.SID] {
		r.owned[ev.SID], r.calls = true, OpenCalls{}
	}
	r.calls.Take(ev)
	switch ev.Kind {
	case KindSessionStart:
		r.left, r.running = false, false
	case KindPrompt:
		r.running = true
	case KindStop, KindError:
		r.running = false
	case KindSessionEnd:
		r.left = ev.Summary == "clear" || ev.Summary == "resume"
	}
}
