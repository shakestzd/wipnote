package hooks

// Limit warnings (feat-033fec2e): when a subscription limit runs hot, the
// session start and prompt hooks tell the agent how to route work.

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// UsageProbeEnv marks the claude process of the usage probe.
const UsageProbeEnv = "WIPNOTE_USAGE_PROBE"

// HotLimit is one subscription limit at warn level or above.
type HotLimit struct {
	Kind, Scope string
	Percent     float64
	ResetsAt    time.Time
	RunsOut     *time.Time // set only when it falls before the reset
	Critical    bool
}

// LimitSource reads the stored limit history. The CLI sets it, because core
// cannot import that store. A nil Hot turns the warnings off.
type LimitSource struct {
	Now func() time.Time
	Hot func(projectDir string, now time.Time) []HotLimit
}

// Limits is the process's limit source.
var Limits LimitSource

const (
	// limitLinesCap keeps one injection under 400 characters.
	limitLinesCap  = 399
	limitOncePre   = "limit-line-"
	limitTimeForm  = "Mon Jan 2 15:04 MST"
	scopedRouting  = "Delegate coding and research with `wipnote delegate spawn --profile standard` or `--profile simple`, or to `--harness codex`."
	offClaude      = "`--harness codex` or `--harness antigravity`"
	accountRouting = "Delegate to " + offClaude + ". Claude workers draw on this limit too."
	// For a scoped limit while an account limit is hot: Claude profiles draw on it.
	scopedOffClaude = "Delegate coding and research to " + offClaude + "."
)

// accountHot reports a hot limit that every Claude model draws on.
func accountHot(hot []HotLimit) bool {
	return slices.ContainsFunc(hot, func(l HotLimit) bool { return l.Kind == "five_hour" || l.Kind == "weekly_all" })
}

// limitsSuppressed reports a delegate worker or the usage probe.
func limitsSuppressed() bool {
	return os.Getenv(DelegateRunEnv) != "" || os.Getenv(UsageProbeEnv) != ""
}

// hotLimits reads the source once. A failing read never fails the hook.
func hotLimits(projectDir string) (hot []HotLimit) {
	if Limits.Hot == nil || Limits.Now == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			LogError("limits", "", fmt.Sprintf("panic: %v", r))
			hot = nil
		}
	}()
	return Limits.Hot(projectDir, Limits.Now())
}

func (l HotLimit) name() string {
	switch l.Kind {
	case "five_hour":
		return "5-hour"
	case "weekly_all":
		return "weekly all-models"
	}
	return "weekly " + l.Scope
}

func (l HotLimit) percent() string { return strconv.FormatFloat(l.Percent, 'f', -1, 64) + "%" }

func (l HotLimit) level() string {
	if l.Critical {
		return "critical"
	}
	return "warn"
}

func (l HotLimit) line(account bool) string {
	s := fmt.Sprintf("Limit %s: %s at %s, resets %s", l.level(), l.name(), l.percent(), l.ResetsAt.Local().Format(limitTimeForm))
	if l.RunsOut != nil {
		s += ", runs out about " + l.RunsOut.Local().Format(limitTimeForm)
	}
	switch {
	case l.Kind != "weekly_scoped":
		return s + ". " + accountRouting
	case account:
		return s + ". " + scopedOffClaude
	}
	return s + ". " + scopedRouting
}

// AddLimitWarning puts a line per newly hot limit before result's context. A
// meter shows once per session and level; compact and resume show it again.
func AddLimitWarning(subcommand string, harness Harness, event *CloudEvent, result *HookResult) {
	if harness != HarnessClaude || (subcommand != "session-start" && subcommand != "user-prompt") || limitsSuppressed() {
		return
	}
	sessionID := resolveSessionIDWithHarness(event)
	projectDir := ResolveProjectDir(event.CWD, event.SessionID)
	if sessionID == "" || result == nil || !IswipnoteProject(projectDir) {
		return
	}
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	if subcommand == "session-start" && (event.Source == "compact" || event.Source == "resume") {
		forgetLimitLines(wipnoteDir, sessionID)
	}
	text := newLimitLines(hotLimits(projectDir), wipnoteDir, sessionID)
	if text == "" {
		return
	}
	if result.AdditionalContext != "" {
		text += "\n" + result.AdditionalContext
	}
	result.AdditionalContext = text
}

// newLimitLines claims and joins the unseen lines, critical first. A line that
// does not fit stays unclaimed, so the next prompt shows it.
func newLimitLines(hot []HotLimit, wipnoteDir, sessionID string) string {
	hot = slices.Clone(hot)
	slices.SortStableFunc(hot, func(a, b HotLimit) int { return cmp.Compare(a.level(), b.level()) })
	var lines []string
	size := 0
	for _, l := range hot {
		line := l.line(accountHot(hot))
		if len(lines) > 0 && size+1+len(line) > limitLinesCap {
			continue
		}
		key := limitOncePre + l.Kind + "-" + l.Scope + "-"
		if !claimSessionOnce(wipnoteDir, sessionID, key+l.level()) {
			continue
		}
		if l.Critical {
			claimSessionOnce(wipnoteDir, sessionID, key+"warn") // a later dip stays quiet
		}
		lines = append(lines, capContext(line, limitLinesCap))
		size += len(line) + 1
	}
	return strings.Join(lines, "\n")
}

// forgetLimitLines drops the session's shown marks: compaction or resume may
// have removed the lines from the agent's context.
func forgetLimitLines(wipnoteDir, sessionID string) {
	dir := filepath.Join(wipnoteDir, "sessions", sessionID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".once-"+limitOncePre) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
