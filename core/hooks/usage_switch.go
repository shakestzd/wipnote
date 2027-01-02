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
	stillMoving bool   // Poll again without exposing this detail to the mod.
	Action      string `json:"action"`
	Notice      string `json:"notice,omitempty"`
	ID          string `json:"id,omitempty"`
	Prompt      string `json:"prompt,omitempty"`
}

func leave(note string) SwitchDecision { return SwitchDecision{Action: "leave", Notice: note} }

func keptSession(dir, sid string) bool {
	_, err := os.Stat(filepath.Join(usageStoreDir(dir), "sessions", sid, "fresh-keep"))
	return err == nil
}

func switchAllowed(dir, sid string, cfg usage.Config) bool {
	return cfg.Handoff && !cfg.FreshStart.Off() && !keptSession(dir, sid)
}

func takenBack(dir string, d delivery, sid string) bool {
	return keptSession(dir, d.Source) || keptSession(dir, sid) || d.Destination != "" && keptSession(dir, d.Destination)
}

func KeepSession(dir, sid string) error {
	if err := writeSessionFile(dir, sid, "fresh-keep", nil); err != nil {
		return err
	}
	noteOutcome(dir, sid, openEvent(dir, sid), usage.OutcomeKept, keptReason, time.Now())
	return nil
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

const CancelNotice = "Switch cancelled. Your prompt goes back to you."
const HeldNotice = "Prompt held. Type /clear to switch or run wipnote usage keep and resend here."

// Keep this pattern aligned with ATTACHED in mods/wipnote-orchestra/hooks/cold.tsx.
var attachedPrompt = regexp.MustCompile(`\[(?:(?:Pasted text|Image|\.\.\.Truncated text|✦ Team setup guide) #\d+|⧉ )`)

func switchable(e *CloudEvent) bool {
	return mainSessionTranscript(e) && holdablePrompt(e.Prompt) && !attachedPrompt.MatchString(e.Prompt) && interactiveSession() && canTakeClaims()
}

// PrepareSwitch answers the mod before the prompt hook sees the prompt.
func PrepareSwitch(dir string, e *CloudEvent) SwitchDecision {
	in := deliveryInput{at: atOffer, dir: dir, sid: e.SessionID, prompt: e.Prompt, now: time.Now()}
	fx := recoverDeliveries(in)
	if d, _ := findIncoming(dir, e.SessionID); d.ID != "" {
		return fx.offer(leave("")) // the prompt hook delivers that one first
	}
	return fx.offer(preparePrompt(dir, e, e.SessionID, true, in.now))
}

// Both the original submission and the last check before clear use this rule.
func decideSwitch(dir string, e *CloudEvent, sid string, now time.Time) (SwitchDecision, thresholdCheck) {
	var check thresholdCheck
	cfg := usage.LoadConfig(dir)
	if !switchable(e) || !switchAllowed(dir, sid, cfg) {
		return leave(""), check
	}
	if workOwner(dir, sid) != "" {
		return leave(""), check // its work is elsewhere, so a clear moves nothing
	}
	if cfg.ColdResumeBlock && coldState(dir, sid, e.TranscriptPath, now).FreshStart {
		return leave(""), check
	}
	check = checkThreshold(e, dir, sid)
	noteThreshold(dir, sid, check, now)
	if check.threshold == 0 || check.missing != "" {
		return leave(check.missing), check
	}
	if !cfg.FreshStart.Asks() {
		return SwitchDecision{Action: "switch", Notice: HeldNotice}, check
	}
	notice := HeldNotice
	if cfg.FreshStart != usage.FreshAsk {
		notice = "Invalid usage.fresh_start " + strings.Join(strings.Fields(string(cfg.FreshStart)), " ") + ". Using ask. " + notice
	}
	return SwitchDecision{Action: "ask", Notice: notice}, check
}

func preparePrompt(dir string, e *CloudEvent, sid string, mod bool, now time.Time) SwitchDecision {
	if !switchable(e) || keptSession(dir, sid) {
		return leave("")
	}
	d := delivery{Source: sid, ID: uuid.NewString(), Text: e.Prompt, Transcript: e.TranscriptPath, Digest: sha256.Sum256([]byte(e.Prompt))}
	if first := activeDelivery(dir, sid); first.mayBlock(now) {
		if first.Destination != "" {
			return SwitchDecision{Action: held, Notice: first.awayNotice()}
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
	if !canSwitchHere(dir, current, source) {
		return no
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

func canSwitchHere(dir, current, source string) bool {
	return current == source && !keptSession(dir, source) && canTakeClaims()
}

// ApproveExplicit saves a handoff for an explicit request without a delivery timer.
func ApproveExplicit(dir, current, source string, st *ColdStatus) SwitchDecision {
	if !canSwitchHere(dir, current, source) {
		return leave("Fresh start not available here. This session was kept with wipnote usage keep, or it has changed.")
	}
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
	data, _ := os.ReadFile(filepath.Join(sessionDirFor(dir, sid), incomingDeliveryFile))
	source, id, _ := strings.Cut(string(data), "\n")
	d := loadDelivery(dir, source, id)
	if d.Destination != "" && d.Destination != sid {
		return delivery{}
	}
	return d
}

// guardPrompt delivers, holds or passes a prompt. What it decides is in res.
func guardPrompt(dir, sid string, e *CloudEvent, now time.Time, res *HookResult) {
	attached := consumeAttachment(dir, sid, e.Prompt) || attachedPrompt.MatchString(e.Prompt)
	refusable := holdablePrompt(e.Prompt) && !attached
	if e.Harness == HarnessClaude {
		fx := recoverDeliveries(deliveryInput{at: atPrompt, dir: dir, sid: sid, prompt: e.Prompt, turn: e.PromptID, transcript: e.TranscriptPath,
			refusable: refusable, system: !refusable && !attached && !strings.HasPrefix(strings.TrimSpace(e.Prompt), "/"), now: now})
		fx.into(res)
		if fx.claimed {
			return
		}
	}
	cold := ""
	if activeDelivery(dir, sid).ID == "" {
		// An unready handoff is not written. The cold guard runs first and names the written one.
		if checkThreshold(e, dir, sid).missing == "" {
			cold = usageColdResume(e, dir, sid, coldResumeInput{}, now)
		}
		if reason := usageColdBlock(e, dir, sid, now); reason != "" {
			res.Decision, res.Reason = "block", reason
			return
		}
	}
	if refusable {
		d := preparePrompt(dir, e, sid, false, now)
		if d.Action != "leave" {
			res.Decision, res.Reason = "block", d.Notice
			return
		}
		cold = joinSessionStartContext(cold, d.Notice)
	}
	res.SystemMessage = joinSessionStartContext(res.SystemMessage, cold)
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
