package limits

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"time"
)

type reportLine struct {
	UsageReport struct {
		RateLimits struct {
			Limits []json.RawMessage `json:"limits"`
		} `json:"rate_limits"`
	} `json:"usage_report"`
}

type reportLimit struct {
	Kind     string     `json:"kind"`
	Percent  *float64   `json:"percent"`
	ResetsAt *time.Time `json:"resets_at"`
	Scope    *struct {
		Model *struct {
			Name string `json:"display_name"`
		} `json:"model"`
	} `json:"scope"`
}

// reportKinds maps the report's meter kinds to ours. Claude Code calls the
// 5-hour meter "session".
var reportKinds = map[string]string{
	"session": KindFiveHour, KindFiveHour: KindFiveHour, KindWeeklyAll: KindWeeklyAll,
	KindWeeklyScoped: KindWeeklyScoped, KindSpendLimit: KindSpendLimit,
}

// ParseUsageReport reads the stream-json log of `claude -p /usage` and returns
// one snapshot per meter in its structured usage report. A meter of an unknown
// kind, or without a readable percent and reset time, is left out.
func ParseUsageReport(log io.Reader, taken time.Time) ([]Snapshot, error) {
	var out []Snapshot
	r := bufio.NewReader(log)
	for {
		line, err := r.ReadBytes('\n')
		var rec reportLine
		if json.Unmarshal(line, &rec) == nil {
			if found := reportSnapshots(rec.UsageReport.RateLimits.Limits, taken); len(found) > 0 {
				out = found
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the usage report holds no limits (this account may have no subscription limits, or claude's /usage output changed)")
	}
	return out, nil
}

// reportSnapshots parses each limit on its own, so one bad value does not
// drop the others.
func reportSnapshots(limits []json.RawMessage, taken time.Time) []Snapshot {
	var out []Snapshot
	for _, raw := range limits {
		var l reportLimit
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		kind, known := reportKinds[l.Kind]
		if !known || l.Percent == nil || l.ResetsAt == nil {
			continue
		}
		s := claudeSnapshot(SourceUsageReport, kind, *l.Percent, *l.ResetsAt, taken)
		if kind == KindWeeklyScoped && l.Scope != nil && l.Scope.Model != nil {
			s.Scope = l.Scope.Model.Name
		}
		out = append(out, s)
	}
	return out
}

type statusWindow struct {
	Used     *float64 `json:"used_percentage"`
	ResetsAt float64  `json:"resets_at"` // epoch seconds
}

// FromStatusLine returns the snapshots in Claude Code's status line input.
// Each window is optional; input without limits gives none.
func FromStatusLine(input []byte, taken time.Time) []Snapshot {
	var feed struct {
		SessionID string `json:"session_id"`
		Model     struct {
			ID string `json:"id"`
		} `json:"model"`
		RateLimits struct {
			FiveHour json.RawMessage `json:"five_hour"`
			SevenDay json.RawMessage `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(input, &feed) != nil {
		return nil
	}
	var out []Snapshot
	add := func(kind string, raw json.RawMessage) {
		var w statusWindow
		if json.Unmarshal(raw, &w) != nil || w.Used == nil || w.ResetsAt <= 0 {
			return
		}
		s := claudeSnapshot(SourceStatusLine, kind, *w.Used, time.Unix(int64(w.ResetsAt), 0), taken)
		s.SessionID, s.Model = feed.SessionID, feed.Model.ID
		out = append(out, s)
	}
	add(KindFiveHour, feed.RateLimits.FiveHour)
	add(KindWeeklyAll, feed.RateLimits.SevenDay)
	return out
}
