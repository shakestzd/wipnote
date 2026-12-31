package session

import "time"

// LoginState keeps missing evidence distinct from a failed login.
type LoginState int

const (
	LoginUnknown LoginState = iota
	SignedIn
	SignedOut
)

type WeeklyQuota struct {
	Percent      float64
	Start, Reset time.Time
	TakenAt      time.Time
	Scope        string
}

type Candidate struct {
	Name   string
	Login  LoginState
	Weekly *WeeklyQuota
}

// Ahead reports whether usage exceeds the elapsed share of the window.
func (q *WeeklyQuota) Ahead(now time.Time) bool {
	if q == nil || now.Before(q.Start) || !now.Before(q.Reset) {
		return false
	}
	return q.Percent > 100*float64(now.Sub(q.Start))/float64(q.Reset.Sub(q.Start))
}

// DefaultHarnessOrder also supplies the fallback order for config warnings.
func DefaultHarnessOrder() []string {
	return []string{HarnessCodex, HarnessAntigravity, HarnessClaude}
}

// RouteHarness chooses among installed workers. A partial order moves named
// harnesses first and keeps the rest as fallbacks.
// Reviews prefer another harness within weekly pace, then the caller within
// pace, then the most quota left. Unknown usage counts as within pace.
func RouteHarness(review bool, candidates []Candidate, author string, order []string, now time.Time) (string, string) {
	eligible := make(map[string]Candidate)
	for _, c := range candidates {
		if c.Login == SignedOut || (review && c.Name == HarnessAntigravity) {
			continue
		}
		eligible[c.Name] = c
	}
	reason := "first eligible harness in preference order"
	var onPaceCaller string
	var best Candidate
	for _, name := range unionNames(order, DefaultHarnessOrder()) {
		c, ok := eligible[name]
		if !ok {
			continue
		}
		if !c.Weekly.Ahead(now) {
			if review && name == author {
				onPaceCaller = name
				continue
			}
			if review && author != "" {
				return name, "review prefers a different harness from " + author
			}
			return name, reason
		}
		reason = name + " is ahead of its weekly quota pace"
		if best.Weekly == nil || c.Weekly.Percent < best.Weekly.Percent {
			best = c
		}
	}
	if onPaceCaller != "" {
		return onPaceCaller, reason
	}
	if best.Weekly != nil {
		return best.Name, "most weekly quota left among workers ahead of pace"
	}
	return "", "no eligible harness for this setup"
}
