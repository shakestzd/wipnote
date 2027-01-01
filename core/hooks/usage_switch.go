package hooks

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/core/usage"
)

type SwitchDecision struct {
	Action string `json:"action"`
	Notice string `json:"notice,omitempty"`
}

type switchMarker struct {
	Source, Transcript, Destination string
	Digest                          [32]byte
	Submit                          bool
}

// A /clear changes the session ID but keeps the same Claude process.
var switchHarness = procid.Harness

func switchPath(dir string) string {
	id, ok := switchHarness()
	if !ok {
		return ""
	}
	return filepath.Join(usageStoreDir(dir), "usage", "clear-"+base64.RawURLEncoding.EncodeToString([]byte(id))+".json")
}

func readSwitch(path string) switchMarker {
	var m switchMarker
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &m) == nil && usableSessionID(m.Source) {
		return m
	}
	return switchMarker{}
}

func (m switchMarker) save(path string) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return filelock.WriteFileAtomic(path, data, 0600)
}

func keptSession(dir, sid string) bool {
	_, err := os.Stat(filepath.Join(usageStoreDir(dir), "sessions", sid, "fresh-keep"))
	return err == nil
}

func KeepSession(dir, sid string) error {
	if err := writeSessionFile(dir, sid, "fresh-keep", nil); err != nil {
		return err
	}
	path := switchPath(dir)
	if m := readSwitch(path); m.Source == sid && m.Destination == "" {
		unlock, err := filelock.GuardStrict(path)
		if err != nil {
			return err
		}
		defer unlock()
		if current := readSwitch(path); current == m {
			if err := os.Remove(path); err != nil {
				return err
			}
			dropHeldPrompt(dir, sid)
		}
	}
	return nil
}

func ManualSwitch(dir, sid string) error {
	path := switchPath(dir)
	unlock, err := filelock.GuardStrict(path)
	if err != nil {
		return err
	}
	defer unlock()
	m := readSwitch(path)
	if m.Source != sid || m.Destination != "" {
		return errors.New("cannot confirm original session")
	}
	m.Submit = false
	return m.save(path)
}

// PrepareSwitch runs before the mod drops a submission. A cold prompt must
// reach UserPrompt so only the settings hook spends its once-per-gap guard.
func PrepareSwitch(dir string, e *CloudEvent) SwitchDecision {
	return decideSwitch(dir, e, e.SessionID, true, time.Now())
}

const heldNotice = "Prompt held. Type /clear to switch or run wipnote usage keep and resend here."

func decideSwitch(dir string, e *CloudEvent, sid string, mod bool, now time.Time) SwitchDecision {
	leave := SwitchDecision{Action: "leave"}
	if !mainSessionTranscript(e) || !holdablePrompt(e.Prompt) || !interactiveSession() || !canTakeClaims() {
		return leave
	}
	cfg := usage.LoadConfig(dir)
	if !cfg.Handoff || cfg.FreshStart == "off" || keptSession(dir, sid) {
		return leave
	}
	path := switchPath(dir)
	if m := readSwitch(path); m.Source == sid {
		if m.Destination != "" {
			return SwitchDecision{"held", "Work moved to session " + m.Destination + "."}
		}
		return SwitchDecision{"held", heldNotice}
	}
	if ColdResumeStatus(dir, sid, e.TranscriptPath, now).FreshStart && cfg.ColdResumeBlock {
		return leave
	}
	check := checkThreshold(e, dir, sid)
	if check.threshold == 0 || check.missing != "" {
		leave.Notice = check.missing
		return leave
	}
	action, notice := "switch", heldNotice
	if cfg.FreshStart == "ask" {
		action = "ask"
	} else if cfg.FreshStart != "auto" {
		notice = "Invalid usage.fresh_start. Using auto. " + notice
	}
	m := switchMarker{Source: sid, Transcript: e.TranscriptPath, Submit: mod && action == "switch"}
	if path == "" || saveHandoff(dir, sid, check.item, check.body, check.context, true) == "" {
		return SwitchDecision{"leave", "Could not prepare a fresh session. Continuing here."}
	}
	return m.hold(dir, path, e.Prompt, SwitchDecision{action, notice})
}

func (m switchMarker) hold(dir, path, prompt string, d SwitchDecision) SwitchDecision {
	unlock, err := filelock.GuardStrict(path)
	if err != nil {
		return SwitchDecision{"leave", "Could not lock the handoff. Continuing here."}
	}
	defer unlock()
	if readSwitch(path).Source != "" {
		return SwitchDecision{"held", heldNotice}
	}
	if err := writeSessionFile(dir, m.Source, coldPromptFile, []byte(prompt)); err != nil {
		return SwitchDecision{"leave", "Could not save the prompt. Continuing here."}
	}
	m.Digest = sha256.Sum256([]byte(prompt))
	if err := m.save(path); err != nil {
		dropHeldPrompt(dir, m.Source)
		return SwitchDecision{"leave", "Could not mark the handoff. Continuing here."}
	}
	return d
}

// The mod reads the text only after the ownership transaction succeeds.
// A dropped submit never reaches UserPrompt, so a retry still sees the file.
func PendingSwitch(dir, sid string) string {
	path := switchPath(dir)
	m := readSwitch(path)
	// Claude can return from command.run before its SessionStart hook finishes.
	deadline := time.Now().Add(5 * time.Second)
	for m.Submit && m.Source != sid && m.Destination == "" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		m = readSwitch(path)
	}
	if m.Destination != sid || !m.Submit {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(usageStoreDir(dir), "sessions", m.Source, coldPromptFile))
	return string(data)
}

func (m switchMarker) take(dir, path string) string {
	text := TakeHeldPrompt(dir, m.Source, m.Transcript)
	if text == "" {
		return ""
	}
	if err := os.Remove(path); err != nil {
		LogError("switch-marker", m.Source, err.Error())
	}
	return text
}

func acknowledgeSwitch(dir, sid, text string) (matched, claimed bool) {
	path := switchPath(dir)
	m := readSwitch(path)
	if m.Destination != sid || !m.Submit || sha256.Sum256([]byte(text)) != m.Digest {
		return false, false
	}
	return true, m.take(dir, path) == text
}

func clearSwitch(dir, sid string, now time.Time) (string, bool) {
	path := switchPath(dir)
	if readSwitch(path).Source == "" {
		return "", false
	}
	const pending = "Prompt held. Ownership transfer pending."
	unlock, err := filelock.GuardStrict(path)
	if err != nil {
		return pending, true
	}
	defer unlock()
	m := readSwitch(path)
	if m.Destination != "" || m.Source == sid || !canTakeClaims() {
		return pending, true
	}
	newest, _ := readHandoffLog(dir)
	rec := newest[m.Source]
	note, ok := ReadSessionEndNote(dir, m.Source)
	if !ok || note.Reason != "clear" || !rec.Fresh || !note.EndTime().After(rec.Time.Add(-time.Second)) {
		return pending, true
	}
	claim, brief := consumeHandoff(dir, sid, rec, note.EndTime().Sub(rec.Time) > freshStartWindow, now)
	_, destination := sessionSwitchFor(dir, m.Source)
	_, consumed := readHandoffLog(dir)
	if destination != sid || consumed[m.Source].Before(rec.Time) {
		return pending, true
	}
	m.Destination = sid
	if err := m.save(path); err != nil {
		return pending, true
	}
	notice := "Work moved from " + m.Source + " to " + sid + "."
	if !m.Submit {
		text := m.take(dir, path)
		if text == "" {
			return pending, true
		}
		notice += "\nUser prompt:\n" + text
	}
	return joinSessionStartContext(claim, brief, notice), true
}

func guardPrompt(dir, sid string, e *CloudEvent, now time.Time) (string, string) {
	if e.Harness == HarnessClaude {
		if matched, ok := acknowledgeSwitch(dir, sid, e.Prompt); matched {
			if !ok {
				return "Prompt already claimed.", ""
			}
			return "", ""
		}
	}
	if reason := usageColdBlock(e, dir, sid, now); reason != "" {
		return reason, ""
	}
	d := decideSwitch(dir, e, sid, false, now)
	if d.Action != "leave" {
		return d.Notice, ""
	}
	if d.Notice != "" {
		return "", strings.TrimSpace(d.Notice)
	}
	return "", usageColdResume(e, dir, sid, coldResumeInput{}, now)
}

// A simultaneous, unmarked /clear must never take a marked offer.
func reservedSwitches(dir string) map[string]bool {
	paths, _ := filepath.Glob(filepath.Join(usageStoreDir(dir), "usage", "clear-*.json"))
	reserved := make(map[string]bool, len(paths))
	for _, path := range paths {
		if m := readSwitch(path); m.Source != "" {
			reserved[m.Source] = true
		}
	}
	return reserved
}
