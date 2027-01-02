package hooks

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shakestzd/wipnote/core/usage"
)

type SwitchDecision struct {
	Action string `json:"action"`
	Notice string `json:"notice,omitempty"`
	ID     string `json:"id,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

func leave(note string) SwitchDecision { return SwitchDecision{Action: "leave", Notice: note} }

func keptSession(dir, sid string) bool {
	for _, name := range []string{"fresh-keep", "fresh-pin"} {
		if _, err := os.Stat(filepath.Join(usageStoreDir(dir), "sessions", sid, name)); err == nil {
			return true
		}
	}
	return false
}

func KeepSession(dir, sid string) error {
	return writeSessionFile(dir, sid, "fresh-keep", nil)
}

func CancelSwitch(dir, source, id string) error {
	unlock, err := deliveryLock(dir, source)
	if err != nil {
		return err
	}
	defer unlock()
	d := loadDelivery(dir, source, id)
	if d.State != held {
		return nil
	}
	d.Cancelled, d.Approved = true, false
	return d.save(dir)
}

const heldNotice = "Prompt held. Type /clear to switch or run wipnote usage keep and resend here."

var attachedPrompt = regexp.MustCompile(`\[(?:(?:Pasted text|Image|\.\.\.Truncated text|✦ Team setup guide) #\d+|⧉ )`)

func switchable(e *CloudEvent) bool {
	return mainSessionTranscript(e) && holdablePrompt(e.Prompt) && !attachedPrompt.MatchString(e.Prompt) && interactiveSession() && canTakeClaims()
}

func PrepareSwitch(dir string, e *CloudEvent) SwitchDecision {
	return preparePrompt(dir, e, e.SessionID, true, time.Now())
}

// Both the original submission and the last check before clear use this rule.
func decideSwitch(dir string, e *CloudEvent, sid string, now time.Time) (SwitchDecision, thresholdCheck) {
	var check thresholdCheck
	cfg := usage.LoadConfig(dir)
	if !switchable(e) || !cfg.Handoff || cfg.FreshStart == "off" || keptSession(dir, sid) {
		return leave(""), check
	}
	if cfg.ColdResumeBlock && ColdResumeStatus(dir, sid, e.TranscriptPath, now).FreshStart {
		return leave(""), check
	}
	check = checkThreshold(e, dir, sid)
	if check.threshold == 0 || check.missing != "" {
		return leave(check.missing), check
	}
	if cfg.FreshStart == "auto" {
		return SwitchDecision{Action: "switch", Notice: heldNotice}, check
	}
	notice := heldNotice
	if cfg.FreshStart != "ask" {
		notice = "Invalid usage.fresh_start " + strings.Join(strings.Fields(string(cfg.FreshStart)), " ") + ". Using ask. " + notice
	}
	return SwitchDecision{Action: "ask", Notice: notice}, check
}

func preparePrompt(dir string, e *CloudEvent, sid string, mod bool, now time.Time) SwitchDecision {
	if !switchable(e) || keptSession(dir, sid) {
		return leave("")
	}
	d := delivery{Source: sid, ID: uuid.NewString(), State: held, Text: e.Prompt, Transcript: e.TranscriptPath, Digest: sha256.Sum256([]byte(e.Prompt))}
	if first := activeDelivery(dir, sid); first.ID != "" {
		if first.Destination != "" {
			return SwitchDecision{Action: held, Notice: "Work moved to session " + first.Destination + "."}
		}
		return d.enqueue(dir)
	}
	answer, check := decideSwitch(dir, e, sid, now)
	if answer.Action == "leave" {
		return answer
	}
	if saveHandoff(dir, sid, check.item, check.body, check.context, true) == "" {
		return leave("Could not prepare a fresh session. Continuing here.")
	}
	d.Automatic = mod && answer.Action == "switch"
	if result := d.enqueue(dir); result.Action != "" {
		return result
	}
	answer.ID = d.ID
	return answer
}

// MaySwitch is the last operation before command.run. Approval lasts for
// this delivery only. A cancelled timer cannot approve a later submission.
func MaySwitch(dir, current, source, id string) SwitchDecision {
	no := leave("Switch cancelled. Your prompt is held.")
	unlock, err := deliveryLock(dir, source)
	if err != nil {
		return no
	}
	defer unlock()
	d := activeDelivery(dir, source)
	if d.ID != id || d.State != held || d.Cancelled || !d.Automatic || d.Approved {
		return no
	}
	if msg := d.problem(); msg != "" {
		return leave(msg)
	}
	note, ended := ReadSessionEndNote(dir, source)
	if current != source || ended && !note.EndTime().Before(d.Created) || len(readDeliveries(dir, source)) != 1 {
		return no
	}
	e := &CloudEvent{Harness: HarnessClaude, SessionID: source, Prompt: d.Text, TranscriptPath: d.Transcript}
	answer, check := decideSwitch(dir, e, source, time.Now())
	if answer.Action != "switch" {
		if answer.Notice != "" {
			return leave(answer.Notice)
		}
		return no
	}
	if saveHandoff(dir, source, check.item, check.body, check.context, true) == "" {
		return no
	}
	d.Approved = true
	if d.save(dir) != nil {
		return no
	}
	return SwitchDecision{Action: "switch", ID: id}
}

func incomingDelivery(dir, sid string) delivery {
	data, _ := os.ReadFile(filepath.Join(sessionDirFor(dir, sid), "incoming-delivery"))
	source, id, _ := strings.Cut(string(data), "\n")
	d := loadDelivery(dir, source, id)
	if d.Destination != sid {
		return delivery{}
	}
	return d
}

func receivePrompt(dir, sid string, e *CloudEvent) (bool, string) {
	d := incomingDelivery(dir, sid)
	if d.ID == "" {
		return false, ""
	}
	same := sha256.Sum256([]byte(e.Prompt)) == d.Digest
	if d.State == delivered {
		if same && time.Since(d.Created) < freshStartWindow {
			return true, "This prompt was already delivered."
		}
		return false, ""
	}
	if msg := d.problem(); msg != "" {
		return true, msg
	}
	if d.Approved && !same {
		return true, "Finish the held delivery before sending another prompt."
	}
	if !d.accept(dir) {
		return true, "Prompt already claimed."
	}
	return true, ""
}

func guardPrompt(dir, sid string, e *CloudEvent, now time.Time) (string, string) {
	if e.Harness == HarnessClaude {
		if matched, reason := receivePrompt(dir, sid, e); matched {
			return reason, ""
		}
	}
	if attachedPrompt.MatchString(e.Prompt) || consumeAttachment(dir, sid, e.Prompt) {
		return "", ""
	}
	if activeDelivery(dir, sid).ID == "" {
		if reason := usageColdBlock(e, dir, sid, now); reason != "" {
			return reason, ""
		}
	}
	d := preparePrompt(dir, e, sid, false, now)
	if d.Action != "leave" {
		return d.Notice, ""
	}
	if d.Notice != "" {
		return "", strings.TrimSpace(d.Notice)
	}
	return "", usageColdResume(e, dir, sid, coldResumeInput{}, now)
}

// The mod can see structured attachments that the settings hook receives
// only as text. Pass a short-lived, single-use digest between the two.
func MarkAttachment(dir, sid, text string) error {
	sum := sha256.Sum256([]byte(text))
	return writeSessionFile(dir, sid, "attached-prompt", sum[:])
}

func consumeAttachment(dir, sid, text string) bool {
	path := filepath.Join(sessionDirFor(dir, sid), "attached-prompt")
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(path)
	if os.Remove(path) != nil || err != nil || time.Since(info.ModTime()) > time.Minute {
		return false
	}
	sum := sha256.Sum256([]byte(text))
	return string(data) == string(sum[:])
}
