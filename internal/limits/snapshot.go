// Package limits records subscription limit readings over time, account-wide,
// and projects when each meter runs out.
package limits

import "time"

// Meter kinds, as `wipnote usage --format json` names them.
const (
	KindFiveHour     = "five_hour"
	KindWeeklyAll    = "weekly_all"
	KindWeeklyScoped = "weekly_scoped"
	KindSpendLimit   = "spend_limit"
)

// Where a reading came from, and how far to trust it.
const (
	SourceUsageReport  = "usage_report"
	SourceStatusLine   = "status_line"
	ProvenanceOfficial = "official"
	ProviderClaude     = "claude"
)

// Snapshot is one meter's reading at one time.
type Snapshot struct {
	Provider   string    `json:"provider"`
	Kind       string    `json:"kind"`
	Scope      string    `json:"scope"` // model family for weekly_scoped
	Percent    float64   `json:"percent"`
	ResetsAt   time.Time `json:"resets_at"`
	TakenAt    time.Time `json:"taken_at"`
	Source     string    `json:"source"`
	Provenance string    `json:"provenance"`
	SessionID  string    `json:"session_id,omitempty"`
	Model      string    `json:"model,omitempty"` // the reporting session's model
}

// claudeSnapshot is an official Claude reading. A reset time names the window,
// and Anthropic's sources differ by fractions of a second, so it is rounded to
// the minute.
func claudeSnapshot(source, kind string, percent float64, resets, taken time.Time) Snapshot {
	return Snapshot{Provider: ProviderClaude, Kind: kind, Percent: percent,
		ResetsAt: resets.Round(time.Minute).UTC(), TakenAt: taken.UTC().Truncate(time.Second),
		Source: source, Provenance: ProvenanceOfficial}
}
