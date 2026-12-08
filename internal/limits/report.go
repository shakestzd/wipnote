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

// Meter is the newest reading of one (provider, kind, scope) and its burn.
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

var kindOrder = map[string]int{KindFiveHour: 0, KindWeeklyAll: 1, KindWeeklyScoped: 2, KindSpendLimit: 3}

// BuildReport gives one meter per (provider, kind, scope) whose newest window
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
		r.Meters = append(r.Meters, meterOf(snaps))
	}
	slices.SortFunc(r.Meters, func(a, b Meter) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(kindOrder[a.Kind], kindOrder[b.Kind]), cmp.Compare(a.Scope, b.Scope))
	})
	return r
}

// meterOf reads one meter's snapshots. The slope runs from the oldest to the
// newest snapshot of the newest one's window.
func meterOf(snaps []Snapshot) Meter {
	byTaken := func(a, b Snapshot) int { return a.TakenAt.Compare(b.TakenAt) }
	slices.SortStableFunc(snaps, byTaken)
	last := snaps[len(snaps)-1]
	first := snaps[slices.IndexFunc(snaps, func(s Snapshot) bool { return s.ResetsAt.Equal(last.ResetsAt) })]
	m := Meter{Provider: last.Provider, Kind: last.Kind, Scope: last.Scope, Percent: last.Percent,
		ResetsAt: last.ResetsAt, TakenAt: last.TakenAt, Source: last.Source, Provenance: last.Provenance}
	m.BurnPerHour, m.ProjectedExhaustion = project(first, last)
	return m
}

// project returns the percent burned per hour and when the meter reaches 100.
// The burn is nil without two readings apart in time. The exhaustion time is
// also nil when nothing is burning or the window resets first.
func project(first, last Snapshot) (*float64, *time.Time) {
	hours := last.TakenAt.Sub(first.TakenAt).Hours()
	if hours <= 0 {
		return nil, nil
	}
	rate := math.Max(0, (last.Percent-first.Percent)/hours)
	shown := math.Round(rate*100) / 100
	if rate == 0 {
		return &shown, nil
	}
	left := math.Max(0, 100-last.Percent) / rate
	if left > last.ResetsAt.Sub(last.TakenAt).Hours() {
		return &shown, nil
	}
	end := last.TakenAt.Add(time.Duration(left * float64(time.Hour))).Round(time.Second)
	return &shown, &end
}
