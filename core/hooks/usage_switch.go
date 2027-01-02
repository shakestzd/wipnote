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
	return changeSwitch(dir, source, id, deliveryFacts{Cancel: true})
}
func WithdrawSwitch(dir, source, id string) error {
	return changeSwitch(dir, source, id, deliveryFacts{Withdraw: true})
}
func changeSwitch(dir, source, id string, f deliveryFacts) error {
	d := loadDelivery(dir, source, id)
	if d.ID == "" {
		return nil
	}
	_, err := advance(dir, d, f)
	return err
}

const heldNotice = "Prompt held. Type /clear to switch or run wipnote usage keep and resend here."

var attachedPrompt = regexp.MustCompile(`\[(?:(?:Pasted text|Image|\.\.\.Truncated text|✦ Team setup guide) #\d+|⧉ )`)

func switchable(e *CloudEvent) bool {
	return mainSessionTranscript(e) && holdablePrompt(e.Prompt) && !attachedPrompt.MatchString(e.Prompt) && interactiveSession() && canTakeClaims()
}

func PrepareSwitch(dir string, e *CloudEvent) SwitchDecision {
	if note := recoverSource(dir, e.SessionID, false); note != "" {
		return leave(note)
	}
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
	d := delivery{Source: sid, ID: uuid.NewString(), Text: e.Prompt, Transcript: e.TranscriptPath, Digest: sha256.Sum256([]byte(e.Prompt))}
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
func MaySwitch(dir, current, source, id string, explicit ...*ColdStatus) SwitchDecision {
	no := leave("Switch cancelled. Your prompt is held.")
	if current != source || keptSession(dir, source) || !canTakeClaims() {
		return no
	}
	if len(explicit) > 0 {
		return approveExplicit(dir, source, explicit[0])
	}
	unlock, err := deliveryLock(dir, source)
	if err != nil {
		return no
	}
	defer unlock()
	d := activeDelivery(dir, source)
	if d.ID != id || d.State != held || !d.Automatic {
		return no
	}

	note, ended := ReadSessionEndNote(dir, source)
	if ended && !note.EndTime().Before(d.Created) || len(pendingDeliveries(dir, source)) != 1 {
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
	if next, err := advanceLocked(dir, d, deliveryFacts{Approve: true}); err != nil || next.State != approved {
		return no
	}
	return SwitchDecision{Action: "switch", ID: id}
}

func approveExplicit(dir, source string, st *ColdStatus) SwitchDecision {
	no := leave("Could not prepare a fresh start. Continuing here.")
	if st.WarmUntil.IsZero() || !usage.LoadConfig(dir).Handoff {
		return no
	}
	check := checkHandoff(dir, source, st.Context)
	if check.missing != "" {
		return leave(check.missing)
	}
	st.Handoff = saveHandoff(dir, source, check.item, check.body, st.Context, true)
	if st.Handoff == "" {
		return no
	}
	return SwitchDecision{Action: "switch"}
}

func incomingDelivery(dir, sid string) delivery {
	data, _ := os.ReadFile(filepath.Join(sessionDirFor(dir, sid), "incoming-delivery"))
	source, id, _ := strings.Cut(string(data), "\n")
	d := loadDelivery(dir, source, id)
	if d.Destination != "" && d.Destination != sid {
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
	if d.State == returned {
		return false, ""
	}
	if d.State != owned || d.Automatic && !same {
		return true, "Finish the held delivery before sending another prompt."
	}
	if next, err := advance(dir, d, deliveryFacts{Accept: true}); err != nil || next.State != delivered {
		return true, "Prompt already claimed."
	}
	return true, ""
}

func guardPrompt(dir, sid string, e *CloudEvent, now time.Time, result *HookResult) (string, string) {
	if !holdablePrompt(e.Prompt) || attachedPrompt.MatchString(e.Prompt) || consumeAttachment(dir, sid, e.Prompt) {
		return "", ""
	}
	if e.Harness == HarnessClaude {
		before := incomingDelivery(dir, sid)
		context := recoverIncoming(dir, sid, false, result)
		if before.ID != "" {
			after := loadDelivery(dir, before.Source, before.ID)
			if after.State == returned && before.Automatic && sha256.Sum256([]byte(e.Prompt)) == before.Digest {
				return after.notice(), ""
			}
			if before.State != owned && after.State == owned {
				result.AdditionalContext = context
			}
		}
		if matched, reason := receivePrompt(dir, sid, e); matched {
			return reason, result.SystemMessage
		}
		if note := joinSessionStartContext(result.SystemMessage, recoverSource(dir, sid, false)); note != "" {
			return "", note
		}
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
