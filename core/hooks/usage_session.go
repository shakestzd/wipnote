package hooks

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/usage"
)

// Session-level usage levers: the handoff written before a session gets huge
// or resumes cold, its pickup in the next session, and the delegation hint.
// They read the transcript tail only on Stop, UserPromptSubmit and
// SessionStart, never on the tool path, and never for a subagent.

const (
	usageHandoffFile  = "handoff.md"
	usageHandoffMax   = 6000 // characters; under 2k tokens
	handoffPickupAge  = 24 * time.Hour
	usageHandoffsName = "handoffs.jsonl"
)

// handoffRecord is one line of usage/handoffs.jsonl: a handoff written, or
// (Consumed set) one picked up by a later session.
type handoffRecord struct {
	Time     time.Time `json:"ts"`
	Session  string    `json:"session"`
	Family   string    `json:"family,omitempty"`
	Item     string    `json:"item,omitempty"`
	Path     string    `json:"path"`
	Context  int64     `json:"context,omitempty"`
	Consumed string    `json:"consumed_by,omitempty"`
}

func handoffsLog(projectDir string) string {
	return filepath.Join(usageStoreDir(projectDir), "usage", usageHandoffsName)
}

func appendHandoffRecord(projectDir string, r handoffRecord) {
	if containerwrite.Active() {
		return // a container worker writes only its own files; this log is shared
	}
	p := handoffsLog(projectDir)
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	data, err := json.Marshal(r)
	if err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
}

// writeUsageHandoff writes the session's handoff brief and records it. It
// returns the file's path, or "" when it could not be written.
func writeUsageHandoff(projectDir, sessionID string, ctx int64) string {
	item := canonicalFamilyActiveWorkItem(projectDir, sessionID)
	body := renderUsageHandoff(projectDir, sessionID, item, ctx)
	if err := writeSessionFile(projectDir, sessionID, usageHandoffFile, []byte(body)); err != nil {
		LogError("usage-handoff", sessionID, fmt.Sprintf("write handoff: %v", err))
		return ""
	}
	path, _ := sessionFilePath(projectDir, sessionID, usageHandoffFile)
	appendHandoffRecord(projectDir, handoffRecord{Time: time.Now().UTC(), Session: sessionID,
		Family: agent.SessionFamilyFor(projectDir, sessionID), Item: item, Path: path, Context: ctx})
	usage.RecordAction(usageStoreDir(projectDir), usage.Action{Session: sessionID, Kind: usage.ActionHandoff, Subject: item, Path: path})
	return path
}

// renderUsageHandoff reuses the compaction resume brief and adds the files
// the session changed.
func renderUsageHandoff(projectDir, sessionID, item string, ctx int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Handoff from session %s\n", sessionID[:minSessionLen(sessionID)])
	fmt.Fprintf(&b, "Written %s at %s tokens of context so a fresh session can continue cheaply.\n\n",
		time.Now().Format("2006-01-02 15:04"), usage.HumanTokens(float64(ctx)))
	if brief := BuildResumeBrief(projectDir, sessionID); brief != "" {
		b.WriteString(strings.Replace(brief, "Your context was compacted.", "The last session handed this off to keep context small.", 1))
		b.WriteString("\n")
	} else if item == "" {
		b.WriteString("No active work item. Check `wipnote wip` for what was in progress.\n")
	}
	if files := sessionFilesTouched(projectDir, sessionID, 20); len(files) > 0 {
		b.WriteString("\n**Files touched:**\n")
		for _, f := range files {
			b.WriteString("- " + f + "\n")
		}
	}
	return clip(b.String(), usageHandoffMax)
}

// sessionFilesTouched lists the files the session wrote, newest first.
func sessionFilesTouched(projectDir, sessionID string, limit int) []string {
	events, _ := readCanonicalToolEvents(projectDir, sessionID)
	seen := map[string]bool{}
	var out []string
	for i := len(events) - 1; i >= 0 && len(out) < limit; i-- {
		switch events[i].Tool {
		case "Write", "Edit", "MultiEdit", "NotebookEdit":
		default:
			continue
		}
		if f := strings.TrimSpace(events[i].Summary); f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// usageHandoffOnStop writes a handoff the first time the session's context
// reaches each threshold and returns the user-only note to show, or "".
func usageHandoffOnStop(event *CloudEvent, projectDir, sessionID string) string {
	if !mainSessionTranscript(event) {
		return ""
	}
	cfg := usage.LoadConfig(projectDir)
	if !cfg.Handoff {
		return ""
	}
	tail, err := usage.Tail(event.TranscriptPath, usage.DefaultTailBudget)
	if err != nil || !tail.Found {
		return ""
	}
	level := usage.HandoffLevel(tail.Context(), cfg.HandoffThresholds)
	if level < 0 || !claimSessionOnce(usageStoreDir(projectDir), sessionID, usage.HandoffKey(cfg.HandoffThresholds[level])) {
		return ""
	}
	path := writeUsageHandoff(projectDir, sessionID, tail.Context())
	if path == "" {
		return ""
	}
	return usage.HandoffMessage(level, tail.Context(), path)
}

// mainSessionTranscript reports whether event belongs to a main session with
// a transcript: subagent transcripts never trigger main-session actions.
func mainSessionTranscript(event *CloudEvent) bool {
	return event != nil && event.Harness == HarnessClaude && event.TranscriptPath != "" &&
		!usage.IsSubagentTranscript(event.TranscriptPath) && !isSubagentEvent(event)
}

// coldResumeInput is what the cold-resume check knows: from SessionStart's
// resume fields when Claude Code sends them, else from the transcript tail.
type coldResumeInput struct {
	ctx     int64
	expired *bool
}

// usageColdResume returns the user-only cold-resume note once per idle gap,
// after writing a handoff, or "" when the cache is warm or the context small.
func usageColdResume(event *CloudEvent, projectDir, sessionID string, in coldResumeInput, now time.Time) string {
	if !mainSessionTranscript(event) {
		return ""
	}
	cfg := usage.LoadConfig(projectDir)
	if !cfg.ColdResume {
		return ""
	}
	tail, _ := usage.Tail(event.TranscriptPath, usage.DefaultTailBudget)
	ctx := in.ctx
	if ctx <= 0 {
		ctx = tail.Context()
	}
	cold := tail.Found && usage.ColdAfter(now.Sub(tail.Last.Time), tail.OneHour)
	if in.expired != nil {
		cold = *in.expired
	}
	if !cold || ctx < int64(cfg.ColdResumeMinContext) {
		return ""
	}
	key := "usage-cold-" + strconv.FormatInt(tail.Last.Time.Unix(), 10)
	if !claimSessionOnce(usageStoreDir(projectDir), sessionID, key) {
		return ""
	}
	path := ""
	if cfg.Handoff {
		path = writeUsageHandoff(projectDir, sessionID, ctx)
	}
	usage.RecordAction(usageStoreDir(projectDir), usage.Action{Session: sessionID, Kind: usage.ActionColdResume, Subject: usage.HumanTokens(float64(ctx))})
	return usage.ColdResumeMessage(ctx, tail.OneHour, cfg.FreshSessionTokens, path)
}

// usageSessionStart is the model-visible context the usage levers add at a
// startup or /clear: the previous session's handoff and the delegation hint.
// Resume and compact are left alone (their injected text is pinned).
func usageSessionStart(event *CloudEvent, projectDir, sessionID string) string {
	if event == nil || event.Harness != HarnessClaude || isSubagentEvent(event) || (event.Source != "startup" && event.Source != "clear" && event.Source != "") {
		return ""
	}
	cfg := usage.LoadConfig(projectDir)
	var parts []string
	if cfg.Handoff {
		if h := pickUpHandoff(projectDir, sessionID, event.Source == "clear", time.Now()); h != "" {
			parts = append(parts, h)
		}
	}
	if cfg.DelegateHint && claimSessionOnce(usageStoreDir(projectDir), sessionID, "usage-delegate-hint") {
		usage.RecordAction(usageStoreDir(projectDir), usage.Action{Session: sessionID, Kind: usage.ActionDelegate})
		parts = append(parts, usage.DelegateHint)
	}
	return joinSessionStartContext(parts...)
}

// pickUpHandoff returns the newest unconsumed handoff another session wrote
// in the last day, preferring this session's family: in full after /clear,
// as a one-line pointer in a new session. It marks it consumed.
func pickUpHandoff(projectDir, sessionID string, full bool, now time.Time) string {
	rec, ok := latestHandoff(projectDir, sessionID, agent.SessionFamilyFor(projectDir, sessionID), now)
	if !ok {
		return ""
	}
	data, err := os.ReadFile(rec.Path)
	if err != nil {
		return ""
	}
	appendHandoffRecord(projectDir, handoffRecord{Time: now.UTC(), Session: rec.Session, Path: rec.Path, Consumed: sessionID})
	if full {
		return clip(string(data), usageHandoffMax)
	}
	what := "the last session"
	if rec.Item != "" {
		what += " on " + rec.Item
	}
	return fmt.Sprintf("A handoff from %s is at %s. Read it instead of re-reading files if you continue that work.", what, rec.Path)
}

// latestHandoff finds the handoff to pick up.
func latestHandoff(projectDir, sessionID, family string, now time.Time) (handoffRecord, bool) {
	f, err := os.Open(handoffsLog(projectDir))
	if err != nil {
		return handoffRecord{}, false
	}
	defer f.Close()
	written := map[string]handoffRecord{}
	consumed := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r handoffRecord
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		if r.Consumed != "" {
			consumed[r.Path+"@"+r.Session] = true
			continue
		}
		written[r.Path+"@"+r.Session+"@"+r.Time.String()] = r
		delete(consumed, r.Path+"@"+r.Session) // a rewrite after a pickup is new
	}
	var best handoffRecord
	found := false
	for _, r := range written {
		if r.Session == sessionID || consumed[r.Path+"@"+r.Session] || now.Sub(r.Time) > handoffPickupAge {
			continue
		}
		better := !found || (r.Family == family) && best.Family != family || ((r.Family == family) == (best.Family == family) && r.Time.After(best.Time))
		if better {
			best, found = r, true
		}
	}
	return best, found
}
