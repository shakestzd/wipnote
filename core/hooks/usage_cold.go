package hooks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/usage"
)

// The cold-resume guard: once the prompt cache has expired, the next call
// re-sends the whole context. The first prompt of each idle gap is held
// (usage.cold_resume_block) and saved, so nothing is spent until the user
// picks a fresh start (the orchestra mod's button, which opens a new session
// in its own tab or falls back to /clear) or sends it again. `wipnote usage
// cold` reports the same state to the mod.

const coldPromptFile = "cold-prompt.md"

// ColdStatus is a session's cold-resume state as `wipnote usage cold` reports it.
type ColdStatus struct {
	SwitchAt int    `json:"switch_at,omitempty"`
	Session  string `json:"session"`
	// Cold: the next call finds the prompt cache expired.
	Cold bool `json:"cold"`
	// FreshStart: cold, the context is large enough and the lever is on, so
	// a fresh session with the handoff is the cheaper way on.
	FreshStart bool    `json:"fresh_start"`
	Context    int64   `json:"context"`
	ResumeCost float64 `json:"resume_units"`
	// FreshCost is set with Label, which shows it.
	FreshCost float64 `json:"fresh_units,omitempty"`
	// WarmUntil is when the cache expires; zero when no call is known.
	WarmUntil time.Time `json:"warm_until,omitzero"`
	// Prompt is the prompt the guard held, until a fresh start takes it.
	Prompt   string `json:"prompt,omitempty"`
	Handoff  string `json:"handoff,omitempty"`
	NotReady string `json:"not_ready,omitempty"`
	// Label is the band's one-line summary when FreshStart is set.
	Label string `json:"label,omitempty"`

	oneHour bool // the session writes its cache for an hour
}

// ColdResumeStatus says whether a fresh start is worth it now, and what it
// costs when it is.
func ColdResumeStatus(projectDir, sessionID, transcript string, now time.Time) ColdStatus {
	return coldState(projectDir, sessionID, transcript, now).priced(projectDir, now)
}

// priced adds the cost of the fresh start that st offers. Only this needs the
// estimate, so a check that shows no cost does not ask for it.
func (st ColdStatus) priced(projectDir string, now time.Time) ColdStatus {
	if !st.FreshStart {
		return st
	}
	est := freshEstimate(projectDir, st.Session, st.oneHour, now)
	st.FreshCost = est.Units
	st.Label = "cache cold · resuming ~" + usage.HumanTokens(st.ResumeCost) + " units · fresh start ~" + usage.HumanTokens(est.Units) + " (" + est.Source() + ")"
	return st
}

// coldState reads the transcript tail. It opens no other transcript and writes
// nothing.
func coldState(projectDir, sessionID, transcript string, now time.Time) ColdStatus {
	st := ColdStatus{Session: sessionID}
	if transcript == "" || usage.IsSubagentTranscript(transcript) {
		return st
	}
	tail, err := usage.Tail(transcript, usage.DefaultTailBudget)
	if err != nil || !tail.Found {
		return st
	}
	cfg := usage.LoadConfig(projectDir)
	if len(cfg.HandoffThresholds) > 0 {
		st.SwitchAt = cfg.HandoffThresholds[0]
	}
	st.Context = tail.Context()
	st.WarmUntil = tail.Last.Time.Add(usage.CacheTTL(tail.OneHour))
	st.Cold = usage.ColdAfter(now.Sub(tail.Last.Time), tail.OneHour)
	st.ResumeCost = usage.RewriteUnits(st.Context, tail.OneHour)
	st.oneHour = tail.OneHour
	// Without handoffs a fresh start has nothing to pick up, so none is offered.
	st.FreshStart = st.Cold && cfg.ColdResume && cfg.Handoff && st.Context >= int64(cfg.ColdResumeMinContext)
	st.Prompt = heldPrompt(projectDir, sessionID, tail.Last.Time)
	return st
}

// freshEstimate is what every notice says a fresh session costs.
func freshEstimate(projectDir, sessionID string, oneHour bool, now time.Time) usage.FreshEstimate {
	est, bad := usage.EstimateFresh(usageStoreDir(projectDir), usage.DefaultProjectsRoot(), usage.LoadConfig(projectDir), oneHour, now)
	logUnreadable("fresh-estimate", sessionID, bad)
	return est
}

// PrepareFreshStart writes the handoff the next session picks up after
// /clear and takes the held prompt it returns, so it is given back once. It returns
// the status with Handoff set ("" when handoffs are off or the write failed).
func PrepareFreshStart(projectDir, sessionID, transcript string, now time.Time) ColdStatus {
	return ManualFreshStart(projectDir, sessionID, transcript, now, false)
}

// ManualFreshStart gives the caller diagnostics even when it explicitly overrides them.
func ManualFreshStart(projectDir, sessionID, transcript string, now time.Time, force bool) ColdStatus {
	st := freshStart(projectDir, sessionID, transcript, now, force)
	if st.Handoff != "" {
		DropReturnedPrompt(projectDir, st)
	}
	return st
}

// DropReturnedPrompt removes the held prompt that st gives back. A prompt st
// does not contain stays on disk: nobody has it yet.
func DropReturnedPrompt(projectDir string, st ColdStatus) {
	if st.Prompt == "" {
		return
	}
	path, err := sessionFilePath(projectDir, st.Session, coldPromptFile)
	if err != nil {
		return
	}
	if data, err := os.ReadFile(path); err == nil && string(data) == st.Prompt {
		_ = os.Remove(path)
	}
}

// FreshStartHandoff writes the handoff as PrepareFreshStart does and leaves
// the held prompt in place, for a new session that has yet to take it. The
// handoff is marked, so the session that takes it also takes the claim.
func FreshStartHandoff(projectDir, sessionID, transcript string, now time.Time) ColdStatus {
	return freshStart(projectDir, sessionID, transcript, now, false)
}

func freshStart(projectDir, sessionID, transcript string, now time.Time, force bool) ColdStatus {
	st := coldState(projectDir, sessionID, transcript, now)
	// WarmUntil is set when a last call was found; the size can be unknown.
	if !st.WarmUntil.IsZero() && usage.LoadConfig(projectDir).Handoff {
		if force {
			check := checkHandoff(projectDir, sessionID, st.Context)
			st.NotReady = check.missing
			st.Handoff = saveHandoff(projectDir, sessionID, check.item, check.body, st.Context, true)
		} else if answer := MaySwitch(projectDir, sessionID, sessionID, "", &st); answer.Action != "switch" {
			st.NotReady = answer.Notice
			st.FreshStart = false
			st.Prompt = ""
		}
	}
	return st.priced(projectDir, now)
}

// usageColdBlock holds the first prompt of an idle gap when the cache is
// cold and the context large: it saves the prompt and returns the reason to
// show, or "" to let the prompt through. Only a prompt a person typed into
// an interactive session is held: never a slash command, a prompt Claude
// Code sends itself (a background task's notice), a headless (-p, SDK) run
// or a delegate worker, where nobody is there to send it again.
func usageColdBlock(event *CloudEvent, projectDir, sessionID string, now time.Time) string {
	if !mainSessionTranscript(event) || !holdablePrompt(event.Prompt) || !interactiveSession() {
		return ""
	}
	cfg := usage.LoadConfig(projectDir)
	if !cfg.ColdResume || !cfg.ColdResumeBlock {
		return ""
	}
	tail, _ := usage.Tail(event.TranscriptPath, usage.DefaultTailBudget)
	if !tail.Found || !usage.ColdAfter(now.Sub(tail.Last.Time), tail.OneHour) || tail.Context() < int64(cfg.ColdResumeMinContext) {
		return ""
	}
	key := "usage-cold-block-" + strconv.FormatInt(tail.Last.Time.Unix(), 10)
	if !usageOnce(usageStoreDir(projectDir), sessionID, key) {
		dropHeldPrompt(projectDir, sessionID) // sent again after the hold: resume as asked
		return ""
	}
	promptPath := ""
	if writeSessionFile(projectDir, sessionID, coldPromptFile, []byte(event.Prompt)) == nil {
		promptPath, _ = sessionFilePath(projectDir, sessionID, coldPromptFile)
	}
	handoff := ""
	if cfg.Handoff {
		if p, err := sessionFilePath(projectDir, sessionID, usageHandoffFile); err == nil {
			if _, statErr := os.Stat(p); statErr == nil {
				handoff = p
			}
		}
	}
	usage.RecordAction(usageStoreDir(projectDir), usage.Action{Session: sessionID, Kind: usage.ActionColdBlock, Subject: usage.HumanTokens(float64(tail.Context()))})
	return usage.ColdBlockMessage(tail.Context(), tail.OneHour, freshEstimate(projectDir, sessionID, tail.OneHour, now), handoff, promptPath)
}

// holdablePrompt reports whether a prompt is one a person typed: not a
// slash command and not a message Claude Code sends itself.
func holdablePrompt(prompt string) bool {
	p := strings.TrimSpace(prompt)
	return p != "" && !strings.HasPrefix(p, "/") && !ingest.IsSystemMessage(p) && !ingest.IsSystemMessage(sanitizePrompt(prompt))
}

// interactiveSession reports whether the hook runs for a session a person
// is at: not a print-mode or SDK run, and not a wipnote delegate worker.
func interactiveSession() bool {
	if os.Getenv(DelegateRunEnv) != "" {
		return false
	}
	return !strings.HasPrefix(os.Getenv("CLAUDE_CODE_ENTRYPOINT"), "sdk")
}

// heldPrompt returns the prompt held in the idle gap that began at last,
// or "": a prompt held in an earlier gap was answered or abandoned.
func heldPrompt(projectDir, sessionID string, last time.Time) string {
	if !usableSessionID(sessionID) {
		return ""
	}
	path := filepath.Join(projectDir, ".wipnote", "sessions", sessionID, coldPromptFile)
	fi, err := os.Stat(path)
	if err != nil || fi.ModTime().Before(last) {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// dropHeldPrompt removes the held prompt once it was sent again here.
func dropHeldPrompt(projectDir, sessionID string) {
	if path, err := sessionFilePath(projectDir, sessionID, coldPromptFile); err == nil {
		_ = os.Remove(path)
	}
}
