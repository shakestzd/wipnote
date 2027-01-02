package hooks

import (
	"strings"
	"unicode/utf8"
)

// deliveryEffects is what recovery decided, for its three readers. It is only
// useful passed on: into a hook response, or to the mod. TestEffectsArePassedOn
// fails when a caller of recoverDeliveries does neither.
type deliveryEffects struct {
	context string // for the model
	notice  string // for the person
	block   string // why this submission is refused
	// returned holds the texts given back, for the mod's prompt box.
	returned []string
	receipts []deliveryReceipt
	// claimed: this session has an unfinished delivery, so it holds no prompt
	// of its own. settled: the handoff of this start is taken care of.
	claimed, settled bool
}

// deliveryReceipt is redeemed once the response that carries it was written.
// Until then the record still says that nobody has seen the text.
type deliveryReceipt struct {
	dir, source, id string
	version         uint64
	facts           deliveryFacts
}

// into adds every effect to the response of a hook.
func (fx deliveryEffects) into(res *HookResult) {
	res.absorb(&HookResult{AdditionalContext: fx.context, SystemMessage: fx.notice, receipts: fx.receipts})
	if fx.block != "" {
		res.Decision, res.Reason = "block", fx.block
	}
}

// absorb adds the text and receipts of o to r.
func (r *HookResult) absorb(o *HookResult) {
	r.AdditionalContext = joinSessionStartContext(r.AdditionalContext, o.AdditionalContext)
	r.SystemMessage = joinSessionStartContext(r.SystemMessage, o.SystemMessage)
	r.receipts = append(r.receipts, o.receipts...)
}

// offer adds the effects to the answer the mod gets for a new prompt. The mod
// redeems no receipt, so the next hook shows a returned prompt again.
func (fx deliveryEffects) offer(d SwitchDecision) SwitchDecision {
	if d.Action == "switch" {
		d.Notice = "" // the mod runs /clear itself
	}
	d.Notice = joinSessionStartContext(fx.notice, d.Notice)
	d.Prompt = strings.Join(fx.returned, "\n\n")
	return d
}

// answer is the reply to one poll for the record in names.
func (fx deliveryEffects) answer(in deliveryInput) SwitchDecision {
	d := loadDelivery(in.dir, in.source, in.id)
	ours := in.sid == d.Source || in.sid == d.Destination
	switch {
	case d.ID == "", d.Destination != "" && !ours, d.State == delivered:
		return SwitchDecision{Action: "done"}
	case d.State == returned:
		return SwitchDecision{Action: returned, ID: d.ID, Prompt: d.returnText(), Notice: d.notice()}
	case d.State == owned && in.sid == d.Source:
		return SwitchDecision{Action: "done", Notice: d.awayNotice()}
	case d.State == owned && !d.Sent.IsZero():
		return SwitchDecision{Action: "done", Notice: "Your prompt was sent here, but its turn is not confirmed. It is kept. Send a follow-up if it does not start."}
	case d.State == owned && !d.Automatic:
		return SwitchDecision{Action: "done", Notice: d.movedNotice() + " " + followUpNotice}
	case d.State == owned:
		return SwitchDecision{Action: "claimed", ID: d.ID, Prompt: d.Text}
	case d.State == held && !ours:
		return SwitchDecision{Action: "manual", Notice: "Prompt held in session " + d.Source + ". Resume that session to send it."}
	case d.State == held:
		return SwitchDecision{Action: "manual", Notice: heldNotice}
	case fx.notice != "":
		return SwitchDecision{Action: "waiting", Notice: fx.notice}
	}
	return SwitchDecision{Action: "waiting", Notice: waitingNotice}
}

func (r *HookResult) redeem() {
	for _, c := range r.receipts {
		d := loadDelivery(c.dir, c.source, c.id)
		if d.ID == "" || c.facts.Wrote && d.Version != c.version {
			continue
		}
		if _, err := advance(c.dir, d, c.facts); err != nil {
			LogError("delivery-receipt", c.source, err.Error())
		}
	}
}

const (
	followUpNotice  = "Your held prompt is not sent yet. Send a follow-up to start the turn."
	releaseNotice   = "run wipnote usage keep to take the prompt back"
	longPromptRunes = 4000
)

func quoted(text string) string { return `"` + strings.Join(strings.Fields(text), " ") + `"` }

func (d delivery) movedNotice() string {
	return "Work moved from " + d.mover() + " to " + d.Destination + "."
}

// awayNotice tells the source session where its bound prompt is.
func (d delivery) awayNotice() string {
	where := "is moving to session " + d.Destination + ", and the move is not confirmed"
	switch {
	case d.State == owned && !d.Sent.IsZero():
		where = "was sent in session " + d.Destination
	case d.State == owned:
		where = "moved to session " + d.Destination + " with the work and is not sent yet"
	}
	return "Your held prompt " + quoted(d.Text) + " " + where + ". Continue there, or " + releaseNotice + "."
}

// forModel is the text a response attaches. The prompt comes before the brief:
// a response over its size limit is cut at the end.
func (d delivery) forModel(dir, brief string, start, withPrompt bool) string {
	head := d.movedNotice()
	if withPrompt {
		if start {
			head += " Send a follow-up to start the turn."
		}
		if d.Attached || !d.Sent.IsZero() {
			head += " The prompt below was already shown in an earlier response, and its turn is not confirmed. If you have done or started it, do not run it again."
		}
		head += "\nUser prompt:\n" + d.Text
		if utf8.RuneCountInString(d.Text) > longPromptRunes {
			head += "\n(If this is cut off, read Text in " + d.path(dir) + ")"
		}
	}
	return joinSessionStartContext(head, d.Claim, brief)
}
