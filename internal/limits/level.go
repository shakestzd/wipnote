package limits

import (
	"encoding/json"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

// How hot a meter runs (feat-033fec2e).
const (
	LevelWarn     = 1
	LevelCritical = 2
)

// staleAfter is how old a reading may be before it says nothing about now.
const staleAfter = 6 * time.Hour

// Thresholds are the percents at which a meter is hot. Warn 0 turns the
// warnings off.
type Thresholds struct{ Warn, Critical float64 }

// ReadThresholds is usage.warnPercent and usage.criticalPercent from the
// layered config, user < project < local. A missing or bad value keeps the
// default.
func ReadThresholds(projectDir string) Thresholds {
	var raw struct {
		Warn     json.RawMessage `json:"warnPercent"`
		Critical json.RawMessage `json:"criticalPercent"`
	}
	paths.ReadLayeredConfig(projectDir, paths.LayeredOptions{Section: "usage"}, &raw)
	t := Thresholds{Warn: percentOr(raw.Warn, 70), Critical: percentOr(raw.Critical, 90)}
	if t.Critical == 0 {
		t.Critical = 90
	}
	return t
}

func percentOr(raw json.RawMessage, fallback float64) float64 {
	v := fallback
	if err := json.Unmarshal(raw, &v); err != nil || v < 0 {
		return fallback
	}
	return v
}

// HotMeter is a meter at warn level or above.
type HotMeter struct {
	Meter
	Level int
}

// HotMeters returns the recent Claude limit windows of r that run hot at now.
// A spend limit is not a window that delegation can route around.
func HotMeters(r Report, t Thresholds, now time.Time) []HotMeter {
	var out []HotMeter
	for _, m := range r.Meters {
		if t.Warn <= 0 || m.Provider != ProviderClaude || m.Kind == KindSpendLimit || now.Sub(m.TakenAt) > staleAfter {
			continue
		}
		switch {
		case m.Percent >= t.Critical:
			out = append(out, HotMeter{m, LevelCritical})
		case m.Percent >= t.Warn || m.ProjectedExhaustion != nil:
			out = append(out, HotMeter{m, LevelWarn})
		}
	}
	return out
}
