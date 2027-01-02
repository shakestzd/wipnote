package usage

import (
	"path/filepath"
	"slices"
	"time"
)

// The report scans whole transcripts. Notices use the bounded firstCall reader
// in estimate.go. See docs/design/fresh-start.md for the sampling windows.

const (
	// WindowDays is how far back the report looks by default, and how far back
	// the estimate in a notice always looks.
	WindowDays = 30
	Window     = WindowDays * 24 * time.Hour
	// MinSample is the fewest ready handoffs a pick-up rate needs, and the
	// fewest fresh sessions a median needs before a notice uses it.
	MinSample = 10
	// FreshReadCalls is how many calls of a fresh session the Read count covers.
	FreshReadCalls = 20
	// CompareDays is how many days are compared on each side of the switch.
	CompareDays = 7
	CompareSpan = CompareDays * 24 * time.Hour
)

// firstEventPossible is the earliest time that a threshold event can have: the
// publication of v0.109.0, the last release without the threshold log. Every
// build that writes the log is newer, so an older time comes from a wrong clock.
var firstEventPossible = time.Date(2027, 1, 1, 5, 11, 15, 0, time.UTC)

// FreshLog is what the store recorded about thresholds, handoffs and workers,
// with the project and the setting that these records belong to.
type FreshLog struct {
	Project         *Project  // the project whose sessions the store records
	Mode            FreshMode // usage.fresh_start, as it is now
	Thresholds      []ThresholdRecord
	Handoffs        []HandoffRecord
	recordedWorkers map[string]bool // ledger and run folders only, before threshold evidence
	Unreadable      []Unreadable
}

// ReadFreshLog reads the records of a store. Without a store all are empty.
func ReadFreshLog(storeDir string) FreshLog {
	if storeDir == "" {
		return FreshLog{}
	}
	t, badT := ReadThresholds(storeDir)
	h, badH := ReadHandoffs(storeDir)
	d, badD := readDelegates(storeDir)
	return FreshLog{Project: ProjectOf(filepath.Dir(storeDir)), Mode: LoadConfig(filepath.Dir(storeDir)).FreshStart,
		Thresholds: t, Handoffs: h, recordedWorkers: d, Unreadable: slices.Concat(badT, badH, badD)}
}

// SwitchedAt is when this store got the version that switches by default: the
// time of its first threshold event, which only that version records. A worker's
// event counts too, since it shows the version as well. A missing time and one
// before firstEventPossible say nothing. ok is false while the store has none.
func (l FreshLog) SwitchedAt() (at time.Time, ok bool) {
	for _, r := range l.Thresholds {
		if !r.Time.Before(firstEventPossible) && (!ok || r.Time.Before(at)) {
			at, ok = r.Time.UTC(), true
		}
	}
	return at, ok
}

// FreshReport holds the figures of one window.
type FreshReport struct {
	Since          time.Time      `json:"since"`
	Until          time.Time      `json:"until"`
	MinSample      int            `json:"min_sample"`
	ReadCalls      int            `json:"read_calls"`
	Events         int            `json:"threshold_events"`
	DelegateEvents int            `json:"threshold_events_in_delegates"`
	Outcomes       []OutcomeCount `json:"threshold_events_by_outcome"`
	PickUp         PickUp         `json:"pick_up"`
	Cost           SwitchCost     `json:"units_per_call"`
	FirstCall      FirstCallCost  `json:"first_call"`
	Reads          FreshReads     `json:"reads"`
	// NoTranscript counts fresh sessions whose transcript the scan did not find.
	NoTranscript int `json:"fresh_sessions_without_transcript"`
}

// OutcomeCount is how many events ended with one outcome.
type OutcomeCount struct {
	Outcome Outcome `json:"outcome"`
	Events  int     `json:"events"`
}

// PickUp is taken handoffs over ready handoffs, one per threshold event, in
// root sessions. Rate is set only when Ready reaches MinSample.
type PickUp struct {
	Taken  int     `json:"taken"`
	Ready  int     `json:"ready"`
	Enough bool    `json:"enough"`
	Rate   float64 `json:"rate,omitempty"`
}

// FirstCallCost is the median cost in units of the first API call of a fresh
// session. Enough means Sessions reaches MinSample in the report window.
type FirstCallCost struct {
	Median   float64 `json:"median_units"`
	Sessions int     `json:"sessions"`
	Enough   bool    `json:"enough"`
}

// FreshReads counts the Read calls among the first FreshReadCalls calls of the
// fresh sessions. A repeat is a file that the source session itself read before
// the fresh session took over.
type FreshReads struct {
	Sessions int `json:"sessions"`
	Reads    int `json:"reads"`
	Median   int `json:"median_per_session"`
	// Compared are the reads of sessions whose source transcript was found.
	Compared      int `json:"compared"`
	Repeats       int `json:"repeats"`
	SourceMissing int `json:"sessions_without_source_transcript"`
}

// How far the comparison around the switch is.
const (
	CompareNone    = "none" // the store recorded no threshold event, so no switch was seen
	CompareDone    = "done"
	CompareRunning = "running" // the second span has not ended
	CompareCut     = "cut"     // the report does not look back to the first span
)

// SwitchCost is units per call of the project's root sessions on each side of
// the switch.
// Compared says that Change is set: Status is CompareDone and both sides have
// calls.
type SwitchCost struct {
	From     time.Time `json:"from,omitzero"`
	Switched time.Time `json:"switched,omitzero"`
	Due      time.Time `json:"due,omitzero"`
	Status   string    `json:"status"`
	Before   SpanCost  `json:"before"`
	After    SpanCost  `json:"after"`
	Compared bool      `json:"compared"`
	// Asks: the store asks at the threshold, so its first event began no switch
	// by default.
	Asks bool `json:"store_asks"`
	// Off: the switch is off in the store now. The figure is about the time when
	// it was not.
	Off    bool    `json:"store_off"`
	Change float64 `json:"change"`
}

// SpanCost is what the calls of one span cost.
type SpanCost struct {
	Calls        int     `json:"calls"`
	Units        float64 `json:"units"`
	UnitsPerCall float64 `json:"units_per_call"`
}

func (s *SpanCost) add(units float64) {
	s.Calls++
	s.Units += units
	s.UnitsPerCall = s.Units / float64(s.Calls)
}

// FreshStart computes the figures from log and the scanned transcripts.
func (a *Aggregate) FreshStart(log FreshLog, since, now time.Time) FreshReport {
	r := FreshReport{Since: since, Until: now, MinSample: MinSample, ReadCalls: FreshReadCalls, Cost: a.switchCost(log, since, now)}
	r.countEvents(ThresholdEvents(log.Thresholds, log.Handoffs), log.delegates())
	sources := log.freshSessions(since, now)
	var firsts []Call
	var reads []int64
	for id, from := range sources {
		head := a.heads[id]
		if head == nil || !head.found {
			r.NoTranscript++
			continue
		}
		firsts = append(firsts, head.first)
		reads = append(reads, int64(len(head.early)))
		r.Reads.add(head, a.heads[from.session], from.at)
	}
	r.FirstCall = firstCallCost(firsts)
	r.Reads.Median = int(percentile(reads, 50))
	return r
}

func (r *FreshReport) countEvents(events []ThresholdEvent, known delegates) {
	by := map[Outcome]int{}
	for _, e := range events {
		if e.Time.Before(r.Since) || e.Time.After(r.Until) {
			continue
		}
		r.Events++
		by[e.Outcome]++
		if !known.isRoot(e.Session) {
			r.DelegateEvents++
			continue
		}
		if e.Ready {
			r.PickUp.Ready++
			if e.Taken {
				r.PickUp.Taken++
			}
		}
	}
	for _, o := range Outcomes {
		if by[o] > 0 {
			r.Outcomes = append(r.Outcomes, OutcomeCount{o, by[o]})
		}
	}
	if r.PickUp.Enough = r.PickUp.Ready >= MinSample; r.PickUp.Enough {
		r.PickUp.Rate = share(float64(r.PickUp.Taken), float64(r.PickUp.Ready))
	}
}

// handOver is the session that a fresh one came from, and when that one took
// over.
type handOver struct {
	session string
	at      time.Time
}

// freshSessions maps each root session that took a handoff in the window to its
// source. A handoff taken again by the same session counts once.
func (l FreshLog) freshSessions(since, now time.Time) map[string]handOver {
	out := map[string]handOver{}
	known := l.delegates()
	for _, h := range l.Handoffs {
		if h.Consumed == "" || !known.isRoot(h.Consumed) || h.Time.Before(since) || h.Time.After(now) {
			continue
		}
		if _, ok := out[h.Consumed]; !ok {
			out[h.Consumed] = handOver{h.Session, h.Time}
		}
	}
	return out
}

func firstCallCost(firsts []Call) FirstCallCost {
	units := make([]int64, len(firsts))
	for i, c := range firsts {
		units[i] = int64(c.Units())
	}
	return FirstCallCost{Median: float64(percentile(units, 50)), Sessions: len(firsts), Enough: len(firsts) >= MinSample}
}

func (f *FreshReads) add(head, source *sessionHead, tookOver time.Time) {
	f.Sessions++
	f.Reads += len(head.early)
	if source == nil {
		f.SourceMissing++
		return
	}
	f.Compared += len(head.early)
	known := map[string]bool{}
	for file, first := range source.files {
		if first.Before(tookOver) {
			known[realPath(file)] = true
		}
	}
	for _, file := range head.early {
		if known[realPath(file)] {
			f.Repeats++
		}
	}
}

// realPath is the file that path leads to. A file that is gone keeps the path
// it was read by.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// switchCost compares the calls of root sessions on both sides of the switch,
// as far as a report of [since, now] can. The switch belongs to one store, so
// only the calls of its project count, whatever was scanned.
func (a *Aggregate) switchCost(log FreshLog, since, now time.Time) SwitchCost {
	at, ok := log.SwitchedAt()
	if !ok {
		return SwitchCost{Status: CompareNone}
	}
	c := SwitchCost{From: at.Add(-CompareSpan), Switched: at, Due: at.Add(CompareSpan), Status: CompareDone, Asks: log.Mode.Asks(), Off: log.Mode.Off()}
	known := log.delegates()
	for _, call := range a.ownCalls {
		if log.Project.Owns(call.from.folder, call.from.cwd) && known.isRoot(call.session) {
			c.add(call)
		}
	}
	switch {
	case since.After(c.From):
		c.Status = CompareCut
	case now.Before(c.Due):
		c.Status = CompareRunning
	case c.Before.Calls > 0 && c.After.Calls > 0:
		c.Compared = true
		c.Change = c.After.UnitsPerCall/c.Before.UnitsPerCall - 1
	}
	return c
}

// add counts a call towards its side of the switch.
func (c *SwitchCost) add(call sessionCall) {
	switch {
	case call.at.Before(c.From) || !call.at.Before(c.Due):
	case call.at.Before(c.Switched):
		c.Before.add(call.units)
	default:
		c.After.add(call.units)
	}
}

// sessionHead is what the figures need of one top-level transcript.
type sessionHead struct {
	first Call
	found bool
	calls int
	early []string             // the files of its Reads in the first FreshReadCalls calls
	files map[string]time.Time // every file it read, and when first
}

// sessionCall is one API call that a session made itself.
type sessionCall struct {
	from    transcriptOrigin
	session string
	at      time.Time
	units   float64
}

// isOwnCall reports whether c is an API call of the session itself. Claude
// Code writes an API error as an answer without tokens; that is no call.
func isOwnCall(c Call, subagent bool) bool {
	return !subagent && !c.Sidechain && c.Context() > 0
}

// add folds in one transcript line of the session's own call. again: the line is another
// block of a call that was counted already.
func (h *sessionHead) add(c Call, again bool, files []string) {
	if !again {
		h.calls++
	}
	if !h.found {
		h.first, h.found = c, true
	}
	for _, f := range files {
		if first, ok := h.files[f]; !ok || c.Time.Before(first) {
			h.files[f] = c.Time
		}
		if h.calls <= FreshReadCalls {
			h.early = append(h.early, f)
		}
	}
}
