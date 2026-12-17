package hooks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// The cold-resume guard: once the prompt cache has expired, the next call
// re-sends the whole context. The first prompt of each idle gap is held
// (usage.cold_resume_block) and saved, so nothing is spent until the user
// picks a fresh start (the orchestra mod's button, or /clear) or sends it
// again. `wipnote usage cold` reports the same state to the mod.

const coldPromptFile = "cold-prompt.md"

// ColdStatus is a session's cold-resume state as `wipnote usage cold` reports it.
type ColdStatus struct {
	Session string `json:"session"`
	// Cold: the next call finds the prompt cache expired.
	Cold bool `json:"cold"`
	// FreshStart: cold, the context is large enough and the lever is on, so
	// a fresh session with the handoff is the cheaper way on.
	FreshStart bool    `json:"fresh_start"`
	Context    int64   `json:"context"`
	ResumeCost float64 `json:"resume_units"`
	FreshCost  float64 `json:"fresh_units"`
	// WarmUntil is when the cache expires; zero when no call is known.
	WarmUntil time.Time `json:"warm_until,omitzero"`
	// Prompt is the prompt the guard held, until a fresh start takes it.
	Prompt  string `json:"prompt,omitempty"`
	Handoff string `json:"handoff,omitempty"`
	// Label is the band's one-line summary when FreshStart is set.
	Label string `json:"label,omitempty"`
}

// ColdResumeStatus reads the transcript tail and says whether a fresh start
// is worth it now. It writes nothing.
func ColdResumeStatus(projectDir, sessionID, transcript string, now time.Time) ColdStatus {
	st := ColdStatus{Session: sessionID}
	if transcript == "" || usage.IsSubagentTranscript(transcript) {
		return st
	}
	tail, err := usage.Tail(transcript, usage.DefaultTailBudget)
	if err != nil || !tail.Found {
		return st
	}
	cfg := usage.LoadConfig(projectDir)
	st.Context = tail.Context()
	st.WarmUntil = tail.Last.Time.Add(usage.CacheTTL(tail.OneHour))
	st.Cold = usage.ColdAfter(now.Sub(tail.Last.Time), tail.OneHour)
	st.ResumeCost = usage.RewriteUnits(st.Context, tail.OneHour)
	st.FreshCost = usage.RewriteUnits(int64(cfg.FreshSessionTokens), false)
	st.FreshStart = st.Cold && cfg.ColdResume && st.Context >= int64(cfg.ColdResumeMinContext)
	if data, err := readSessionFile(projectDir, sessionID, coldPromptFile); err == nil {
		st.Prompt = string(data)
	}
	if st.FreshStart {
		st.Label = "cache cold · resuming ~" + usage.HumanTokens(st.ResumeCost) + " units · fresh start ~" + usage.HumanTokens(st.FreshCost)
	}
	return st
}

// PrepareFreshStart writes the handoff the next session picks up after
// /clear and takes the held prompt, so it is given back once. It returns
// the status with Handoff set ("" when handoffs are off or the write failed).
func PrepareFreshStart(projectDir, sessionID, transcript string, now time.Time) ColdStatus {
	st := ColdResumeStatus(projectDir, sessionID, transcript, now)
	if st.Context > 0 && usage.LoadConfig(projectDir).Handoff {
		st.Handoff = writeUsageHandoff(projectDir, sessionID, st.Context)
	}
	if path, err := sessionFilePath(projectDir, sessionID, coldPromptFile); err == nil {
		_ = os.Remove(path)
	}
	return st
}

// usageColdBlock holds the first prompt of an idle gap when the cache is
// cold and the context large: it saves the prompt and returns the reason to
// show, or "" to let the prompt through. A slash command is never held.
func usageColdBlock(event *CloudEvent, projectDir, sessionID string, now time.Time) string {
	if !mainSessionTranscript(event) || strings.HasPrefix(strings.TrimSpace(event.Prompt), "/") {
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
		return "" // sent again after the hold: resume as asked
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
	return usage.ColdBlockMessage(tail.Context(), tail.OneHour, cfg.FreshSessionTokens, handoff, promptPath)
}

// readSessionFile reads a file from the session folder without creating it.
func readSessionFile(projectDir, sessionID, name string) ([]byte, error) {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) || sessionID == "." || sessionID == ".." {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(projectDir, ".wipnote", "sessions", sessionID, name))
}
