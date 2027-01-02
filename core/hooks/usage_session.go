package hooks

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/fsprobe"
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
	// SwitchID links records for people tracing a session switch.
	SwitchID string    `json:"switch_id,omitempty"`
	Time     time.Time `json:"ts"`
	Session  string    `json:"session"`
	Family   string    `json:"family,omitempty"`
	Item     string    `json:"item,omitempty"`
	Path     string    `json:"path"`
	Context  int64     `json:"context,omitempty"`
	Consumed string    `json:"consumed_by,omitempty"`
	// Fresh: written because a fresh start was asked for, so the session after
	// the /clear also takes the work item claim.
	Fresh bool `json:"fresh_start,omitempty"`
}

func handoffsLog(projectDir string) string {
	return filepath.Join(usageStoreDir(projectDir), "usage", usageHandoffsName)
}

// appendHandoffRecord returns once the record is on disk. A receipt ends a
// switch, so it is written last and must not be lost after the caller moved on.
func appendHandoffRecord(projectDir string, r handoffRecord) error {
	if containerwrite.Active() {
		return nil // a container worker writes only its own files; this log is shared
	}
	p := handoffsLog(projectDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if err == nil {
		fsprobe.Touch(fsprobe.OpSync, p)
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return filelock.SyncDir(filepath.Dir(p)) // the log may be new
}

const handoffFileLimit = 20

// writeUsageHandoff writes the session's handoff brief and records it. It
// returns the file's path, or "" when it could not be written.
func writeUsageHandoff(projectDir, sessionID string, ctx int64) string {
	st := loadResumeState(projectDir, sessionID, "")
	item := st.ID
	body := renderUsageHandoff(projectDir, sessionID, item, renderResumeBrief(st), ctx)
	return saveHandoff(projectDir, sessionID, item, body, ctx, false)
}

func saveHandoff(projectDir, sessionID, item, body string, ctx int64, fresh bool) string {
	if err := writeSessionFile(projectDir, sessionID, usageHandoffFile, []byte(body)); err != nil {
		LogError("usage-handoff", sessionID, fmt.Sprintf("write handoff: %v", err))
		return ""
	}
	path, _ := sessionFilePath(projectDir, sessionID, usageHandoffFile)
	// A handoff that is not in the log is never picked up, so it counts as not written.
	if err := appendHandoffRecord(projectDir, handoffRecord{Time: time.Now().UTC(), Session: sessionID,
		Family: agent.SessionFamilyFor(projectDir, sessionID), Item: item, Path: path, Context: ctx, Fresh: fresh}); err != nil {
		LogError("usage-handoff", sessionID, fmt.Sprintf("record handoff: %v", err))
		return ""
	}
	usage.RecordAction(usageStoreDir(projectDir), usage.Action{Session: sessionID, Kind: usage.ActionHandoff, Subject: item, Path: path})
	return path
}

// renderUsageHandoff wraps brief, a compaction resume brief, and adds the
// files the session changed.
func renderUsageHandoff(projectDir, sessionID, item, brief string, ctx int64) string {
	return handoffBody(sessionID, item, brief, ctx, sessionFilesTouched(projectDir, sessionID, handoffFileLimit))
}

func handoffBody(sessionID, item, brief string, ctx int64, files []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Handoff from session %s\n", sessionID[:minSessionLen(sessionID)])
	size := "" // unknown after a compaction that did not record it
	if ctx > 0 {
		size = " at " + usage.HumanTokens(float64(ctx)) + " tokens of context"
	}
	fmt.Fprintf(&b, "Written %s%s so a fresh session can continue cheaply.\n\n", time.Now().Format("2006-01-02 15:04"), size)
	if brief != "" {
		b.WriteString(strings.Replace(brief, "Your context was compacted.", "The last session handed this off to keep context small.", 1))
		b.WriteString("\n")
	} else if item == "" {
		b.WriteString("No active work item. Check `wipnote wip` for what was in progress.\n")
	}
	if strings.HasPrefix(brief, compactDetails) && b.Len() >= usageHandoffMax {
		return b.String()
	}
	if len(files) > 0 {
		b.WriteString("\n**Files touched:**\n")
		for _, f := range files {
			b.WriteString("- " + f + "\n")
		}
	}
	return clip(b.String(), usageHandoffMax)
}

// sessionFilesTouched lists the files the session wrote, newest first.
func sessionFilesTouched(projectDir, sessionID string, limit int) []string {
	files, _ := sessionEdits(projectDir, sessionID, limit)
	return files
}

func sessionEdits(projectDir, sessionID string, limit int) ([]string, time.Time) {
	var edited time.Time
	events, _ := readCanonicalToolEvents(projectDir, sessionID)
	seen := map[string]bool{}
	var out []string
	for i := len(events) - 1; i >= 0 && len(out) < limit; i-- {
		switch events[i].Tool {
		case "Write", "Edit", "MultiEdit", "NotebookEdit":
		default:
			continue
		}
		if events[i].TS > edited.Unix() {
			edited = time.Unix(events[i].TS, 0)
		}
		if f := strings.TrimSpace(events[i].Summary); f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out, edited
}

func usageHandoffOnStop(event *CloudEvent, dir, session string) *HookResult {
	result := thresholdOnStop(event, dir, session)
	if event.Harness == HarnessClaude {
		recoverDeliveries(deliveryInput{at: atStop, dir: dir, sid: session, turn: event.PromptID, transcript: event.TranscriptPath, now: time.Now()}).into(result)
	}
	return result
}

func thresholdOnStop(event *CloudEvent, dir, session string) *HookResult {
	check := checkThreshold(event, dir, session)
	result := &HookResult{Continue: true}
	if check.threshold == 0 {
		return result
	}
	store := usageStoreDir(dir)
	if check.missing != "" {
		if !event.StopHookActive && usageOnce(store, session, usage.HandoffBlockKey(check.threshold)) {
			return &HookResult{Decision: "block", Reason: check.missing}
		}
		result.SystemMessage = check.missing
		return result
	}
	if usageOnce(store, session, usage.HandoffKey(check.threshold)) {
		if path := saveHandoff(dir, session, check.item, check.body, check.context, false); path != "" {
			result.SystemMessage = usage.HandoffMessage(check.level, check.context, path, check.mode)
		}
	}
	return result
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
	if !usageOnce(usageStoreDir(projectDir), sessionID, key) {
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
// startup or /clear: a handoff (the previous session's, or the one the
// launcher named) and the delegation hint.
// Resume and compact are left alone (their injected text is pinned).
func usageSessionStart(event *CloudEvent, projectDir, sessionID string) string {
	if event == nil || isSubagentEvent(event) {
		return ""
	}
	if event.Source != "startup" && event.Source != "clear" && event.Source != "" {
		return ""
	}
	if event.Harness != HarnessClaude && handoffFromEnv(event) == "" && event.Source != "clear" {
		return ""
	}
	cfg := usage.LoadConfig(projectDir)
	var parts []string
	if h := startupHandoff(event, projectDir, sessionID, cfg, time.Now()); h != "" {
		parts = append(parts, h)
	}
	parts = append(parts, delegateHint(event, projectDir, sessionID))
	return joinSessionStartContext(parts...)
}

func delegateHint(event *CloudEvent, projectDir, sessionID string) string {
	if event.Harness != HarnessClaude || !usage.LoadConfig(projectDir).DelegateHint || !usageOnce(usageStoreDir(projectDir), sessionID, "usage-delegate-hint") {
		return ""
	}
	usage.RecordAction(usageStoreDir(projectDir), usage.Action{Session: sessionID, Kind: usage.ActionDelegate})
	return usage.DelegateHint
}

// pickUpHandoff returns a handoff an ended session wrote, so a session that
// is still running never hands its brief to an unrelated one.
//   - After /clear it takes the session that just ended by /clear (within
//     clearPickupWindow), re-renders its brief so work done after the
//     threshold is in it, gives it in full and marks it consumed.
//   - In a new session it gives a one-line pointer to the newest ended
//     session's handoff, preferring this session's family, and consumes
//     nothing: a pointer costs one line and the /clear successor still needs
//     the brief.
func pickUpHandoff(projectDir, sessionID string, afterClear bool, now time.Time) string {
	rec, ok := latestHandoff(projectDir, sessionID, agent.SessionFamilyFor(projectDir, sessionID), afterClear, now)
	if !ok {
		return ""
	}
	if !afterClear {
		return handoffPointer("the last session", rec)
	}
	return joinSessionStartContext(consumeHandoff(projectDir, sessionID, rec, false, now))
}

// handoffPointer is the one line that says where rec's brief is.
func handoffPointer(from string, rec handoffRecord) string {
	if rec.Item != "" {
		from += " on " + rec.Item
	}
	return fmt.Sprintf("A handoff from %s is at %s. Read it instead of re-reading files if you continue that work.", from, rec.Path)
}

// consumeHandoff returns claim context and the brief. If another session
// took the handoff, return only a pointer to the original file.
func consumeHandoff(projectDir, sessionID string, rec handoffRecord, named bool, now time.Time) (claim, brief string) {
	tx := ownershipSwitch{dir: projectDir, to: sessionID, rec: rec, named: named, now: now}
	claim, brief, err := tx.run()
	if errors.Is(err, errHandoffTaken) {
		return "", handoffPointer("session "+rec.Session, rec)
	}
	if err != nil {
		LogError("handoff-claim", sessionID, err.Error())
		data, _ := os.ReadFile(rec.Path)
		return "", "Ownership transfer pending. Retry on session start.\n" + clip(string(data), usageHandoffMax)
	}
	return claim, brief
}

// readHandoffLog returns each session's newest handoff and when a handoff
// of that session was last consumed.
func readHandoffLog(projectDir string) (map[string]handoffRecord, map[string]time.Time) {
	newest := map[string]handoffRecord{}
	consumed := map[string]time.Time{}
	f, err := os.Open(handoffsLog(projectDir))
	if err != nil {
		return newest, consumed
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r handoffRecord
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.Session == "" {
			continue
		}
		if r.Consumed != "" {
			if r.Time.After(consumed[r.Session]) {
				consumed[r.Session] = r.Time
			}
			continue
		}
		if cur, ok := newest[r.Session]; !ok || r.Time.After(cur.Time) {
			newest[r.Session] = r
		}
	}
	return newest, consumed
}

// clearPickupWindow is how recently the session before a /clear must have
// ended for its successor to take its handoff.
const clearPickupWindow = 2 * time.Minute

// latestHandoff finds the handoff to pick up: one per session (the newest),
// not yet consumed, written by a session that has ended.
func latestHandoff(projectDir, sessionID, family string, afterClear bool, now time.Time) (handoffRecord, bool) {
	newest, consumed := readHandoffLog(projectDir)
	var best handoffRecord
	var bestEnd time.Time
	found := false
	for sid, r := range newest {
		if sid == sessionID || !consumed[sid].Before(r.Time) || now.Sub(r.Time) > handoffPickupAge {
			continue // a handoff consumed after it was written is used up
		}
		if d := activeDelivery(projectDir, sid); d.mayBlock(now) {
			continue // reserved for the session after its clear
		}
		note, ok := ReadSessionEndNote(projectDir, sid)
		end := note.EndTime()
		if !ok || end.IsZero() {
			continue // still running
		}
		if afterClear && (note.Reason != "clear" || now.Sub(end) > clearPickupWindow || end.After(now.Add(time.Minute))) {
			continue
		}
		var better bool
		switch {
		case !found:
			better = true
		case afterClear:
			better = end.After(bestEnd) // the session that ended last is the one /clear replaced
		default:
			same, bestSame := r.Family != "" && r.Family == family, best.Family != "" && best.Family == family
			better = same && !bestSame || same == bestSame && r.Time.After(best.Time)
		}
		if better {
			best, bestEnd, found = r, end, true
		}
	}
	return best, found
}
