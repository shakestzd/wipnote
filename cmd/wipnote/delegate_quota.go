package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/limits"
)

// One hour moves weekly pace by less than one percentage point.
const currentQuotaAge = time.Hour

const quotaWeek = 7 * 24 * time.Hour

// outsideWeek reports a reading that its own week rules out, such as one with a
// mistyped reset. The report joins the readings of a window, so one of these
// would lend its percentage or its reset to a valid one.
func outsideWeek(s limits.Snapshot, now time.Time) bool {
	return s.TakenAt.Before(s.ResetsAt.Add(-quotaWeek)) || s.TakenAt.After(now)
}

func spawnWeeklyQuota(o *session.SpawnOptions, now time.Time) *session.WeeklyQuota {
	_, profile, _ := o.Config.Resolve(o.Profile)
	model := strings.TrimPrefix(strings.ToLower(cmp.Or(o.Model, session.FlagValue(o.Extra), profile.Model)), "claude-")
	model, _, _ = strings.Cut(model, "[")
	family, _, _ := strings.Cut(model, "-")
	history := slices.DeleteFunc(limits.DefaultStore().TryHistory(), func(s limits.Snapshot) bool { return outsideWeek(s, now) })
	var best *session.WeeklyQuota
	for _, m := range limits.BuildReport(history, now).Meters {
		if m.Provider != limits.ProviderClaude {
			continue
		}
		switch m.Kind {
		case limits.KindWeeklyScoped:
			if family == "" || !strings.EqualFold(family, m.Scope) {
				continue
			}
		case limits.KindWeeklyAll:
		default:
			continue
		}
		q := &session.WeeklyQuota{Percent: m.Percent, Start: m.ResetsAt.Add(-quotaWeek), Reset: m.ResetsAt, TakenAt: m.TakenAt, Scope: m.Scope}
		// Different reset dates can make the lower percentage bind first.
		ahead, previousAhead := q.Ahead(now), best.Ahead(now)
		if best == nil || (ahead && !previousAhead) || (ahead == previousAhead && q.Percent > best.Percent) {
			best = q
		}
	}
	return best
}

func quotaReason(q *session.WeeklyQuota, now time.Time) string {
	const unknown = ". Codex and Antigravity weekly usage unknown"
	if q == nil {
		return "Claude weekly usage unknown" + unknown
	}
	age := now.Sub(q.TakenAt)
	prefix, scope := "", ""
	if age > currentQuotaAge {
		prefix = "at least "
	}
	if q.Scope != "" {
		scope = q.Scope + " "
	}
	return fmt.Sprintf("Claude has used %s%g%% of its %sweek (%s ago)", prefix, q.Percent, scope, humanSpan(age)) + unknown
}
