package limits

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Report is the `wipnote usage --format json` contract, schema 1. Another
// program reads it: change a field only with a new schema number.
type Report struct {
	Schema      int       `json:"schema"`
	GeneratedAt time.Time `json:"generated_at"`
	Meters      []Meter   `json:"meters"`
}

// Meter is the current reading of one (provider, kind, scope) and its burn.
type Meter struct {
	Provider            string     `json:"provider"`
	Kind                string     `json:"kind"`
	Scope               string     `json:"scope"`
	Percent             float64    `json:"percent"`
	ResetsAt            time.Time  `json:"resets_at"`
	TakenAt             time.Time  `json:"taken_at"`
	Source              string     `json:"source"`
	Provenance          string     `json:"provenance"`
	BurnPerHour         *float64   `json:"burn_per_hour"`
	ProjectedExhaustion *time.Time `json:"projected_exhaustion"`
}

type meterID struct{ provider, kind, scope string }

func (s Snapshot) meter() meterID { return meterID{s.Provider, s.Kind, s.Scope} }

// minSpan is the shortest stretch of readings a burn rate is read from: over
// a few minutes one percent step looks like a very steep burn.
const minSpan = 30 * time.Minute

var kindOrder = map[string]int{KindFiveHour: 0, KindWeeklyAll: 1, KindWeeklyScoped: 2, KindSpendLimit: 3}

// BuildReport gives one meter per (provider, kind, scope) with a window that
// has not reset at now.
func BuildReport(history []Snapshot, now time.Time) Report {
	byMeter := map[meterID][]Snapshot{}
	for _, s := range history {
		if s.ResetsAt.After(now) {
			byMeter[s.meter()] = append(byMeter[s.meter()], s)
		}
	}
	r := Report{Schema: 1, GeneratedAt: now.UTC().Truncate(time.Second), Meters: []Meter{}}
	for _, snaps := range byMeter {
		r.Meters = append(r.Meters, meterOf(snaps, r.GeneratedAt))
	}
	slices.SortFunc(r.Meters, func(a, b Meter) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(kindOrder[a.Kind], kindOrder[b.Kind]), cmp.Compare(a.Scope, b.Scope))
	})
	return r
}

// meterOf reads one meter's snapshots. The current window is the latest reset,
// not the latest capture. A meter never falls within a window, so a lower
// reading is stale: the meter is the window's highest percent as of its latest
// reading, so taken_at says when the meter was last checked.
func meterOf(snaps []Snapshot, now time.Time) Meter {
	slices.SortStableFunc(snaps, func(a, b Snapshot) int {
		return cmp.Or(a.ResetsAt.Compare(b.ResetsAt), a.TakenAt.Compare(b.TakenAt))
	})
	newest := snaps[len(snaps)-1]
	window := snaps[slices.IndexFunc(snaps, func(s Snapshot) bool { return s.ResetsAt.Equal(newest.ResetsAt) }):]
	first, top := window[0], window[0]
	for _, s := range window {
		if s.Percent >= top.Percent {
			top = s
		}
	}
	top.TakenAt = newest.TakenAt
	m := Meter{Provider: top.Provider, Kind: top.Kind, Scope: top.Scope, Percent: top.Percent,
		ResetsAt: top.ResetsAt, TakenAt: top.TakenAt, Source: top.Source, Provenance: top.Provenance}
	if top.TakenAt.Sub(first.TakenAt) >= minSpan {
		m.BurnPerHour, m.ProjectedExhaustion = project(first, top)
	}
	if end := m.ProjectedExhaustion; end != nil && end.Before(now) {
		m.ProjectedExhaustion = nil
	}
	return m
}

// project returns the percent burned per hour from first to top, which are
// apart in time, and when the meter reaches 100. The exhaustion time is nil
// when nothing is burning or the window resets first.
func project(first, top Snapshot) (*float64, *time.Time) {
	rate := (top.Percent - first.Percent) / top.TakenAt.Sub(first.TakenAt).Hours()
	shown := math.Round(rate*100) / 100
	if rate <= 0 {
		return &shown, nil
	}
	left := math.Max(0, 100-top.Percent) / rate
	if left > top.ResetsAt.Sub(top.TakenAt).Hours() {
		return &shown, nil
	}
	end := top.TakenAt.Add(time.Duration(left * float64(time.Hour))).Round(time.Second)
	return &shown, &end
}
