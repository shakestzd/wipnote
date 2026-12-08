package main

// The hooks' limit source (feat-033fec2e): core cannot import the limit store,
// so the CLI reads it for them.

import (
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/limits"
)

func init() {
	hooks.Limits = hooks.LimitSource{Now: func() time.Time { return usageNow() }, Hot: storedHotLimits}
}

// hookHistoryMax is the largest history a prompt or edit hook reads.
const hookHistoryMax = 1 << 20

// storedHotLimits reads the history once. A read error says nothing and only
// reaches the hook error log.
func storedHotLimits(projectDir string, now time.Time) []hooks.HotLimit {
	thresholds := limits.ReadThresholds(projectDir)
	if thresholds.Warn <= 0 {
		return nil
	}
	history, err := limits.DefaultStore().HistoryWithin(hookHistoryMax)
	if err != nil {
		hooks.LogError("limits", "", err.Error())
		return nil
	}
	var out []hooks.HotLimit
	for _, m := range limits.HotMeters(limits.BuildReport(history, now), thresholds, now) {
		out = append(out, hooks.HotLimit{Kind: m.Kind, Scope: m.Scope, Percent: m.Percent, ResetsAt: m.ResetsAt,
			RunsOut: m.ProjectedExhaustion, Critical: m.Level == limits.LevelCritical})
	}
	return out
}
