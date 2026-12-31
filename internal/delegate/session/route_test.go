package session

import (
	"strings"
	"testing"
	"time"
)

func TestRouteHarness(t *testing.T) {
	start := time.Unix(0, 0)
	now := start.Add(84 * time.Hour)
	quota := func(percent float64) *WeeklyQuota {
		return &WeeklyQuota{Percent: percent, Start: start, Reset: start.Add(168 * time.Hour)}
	}
	claude := Candidate{Name: "claude", Login: SignedIn}
	codex := Candidate{Name: "codex"}
	agy := Candidate{Name: "antigravity"}
	low := Candidate{Name: "claude", Weekly: quota(85)}
	out := Candidate{Name: "codex", Login: SignedOut}
	all := []Candidate{claude, agy, codex}
	first := []string{"claude"}
	for _, tt := range []struct {
		name                 string
		candidates           []Candidate
		order                []string
		review               bool
		author, want, reason string
	}{
		{"unknown eligible", all, nil, false, "", "codex", "order"},
		{"configured", all, first, false, "", "claude", "order"},
		{"skip signed out", []Candidate{claude, out, agy}, nil, false, "", "antigravity", "order"},
		{"none", []Candidate{out}, nil, false, "", "", "eligible"},
		{"ahead", []Candidate{low, codex}, first, false, "", "codex", "weekly"},
		{"on pace", []Candidate{{Name: "claude", Weekly: quota(50)}, codex}, first, false, "", "claude", "order"},
		{"all ahead", []Candidate{low, {Name: "codex", Weekly: quota(60)}}, first, false, "", "codex", "most"},
		{"review", all, nil, true, "codex", "claude", "review"},
		{"review pace before independence", []Candidate{{Name: "codex", Weekly: quota(10)}, {Name: "claude", Weekly: quota(99)}}, nil, true, "codex", "codex", "weekly"},
		{"review all ahead", []Candidate{{Name: "codex", Weekly: quota(60)}, {Name: "claude", Weekly: quota(99)}}, nil, true, "codex", "codex", "most"},
		{"review fallback", []Candidate{agy, codex}, nil, true, "codex", "codex", "order"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, why := RouteHarness(tt.review, tt.candidates, tt.author, tt.order, now)
			if got != tt.want || !strings.Contains(why, tt.reason) || strings.Contains(why, "signed in") {
				t.Errorf("got %q (%q), want %q (%q)", got, why, tt.want, tt.reason)
			}
		})
	}
}
