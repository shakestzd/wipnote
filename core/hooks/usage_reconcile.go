package hooks

import (
	"crypto/sha256"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

const (
	held            = "held"
	approved        = "approved"
	cleared         = "cleared"
	owned           = "owned"
	delivered       = "delivered"
	returned        = "returned"
	approvalLease   = 30 * time.Second
	waitingNotice   = "Prompt held. Waiting for ownership before submitting."
	checkThere      = "Check there before you send it again."
	moveFailed      = "Ownership transfer failed. The prompt is still held for retry."
	cancelledNotice = "Switch cancelled. Prompt returned."
	queuedNotice    = "Another prompt went first. Queued prompt returned."
)

// Keep the transition contract in docs/design/fresh-start.md in sync.
// An owned self-edge records an attachment, its written response, or a return
// to manual follow-up. An owned record moves on to the next session when its
// destination is itself cleared. A returned self-edge records who has seen it.
var deliveryTransitions = map[string][]string{
	"":        {held},
	held:      {approved, cleared, returned},
	approved:  {held, cleared, returned},
	cleared:   {owned, returned},
	owned:     {owned, cleared, delivered, returned},
	delivered: nil,
	returned:  {returned},
}

type deliveryFacts struct {
	Now                                      time.Time
	ClearTo, ReturnReason, Claim             string
	Approve, Cancel, Withdraw, Resume, Owned bool
	Attach, Cut, Submit, Manual, Wrote       bool
	SeenBySource, SeenByFresh                bool
	// Turn is the id of the submission or of the turn that Stopped. Started,
	// Answered and Read come from the transcript, see turnProof.
	Turn                             string
	Stopped, Started, Answered, Read bool
	OtherTurn                        bool // without ids: not the prompt's turn Stopped
	Running                          bool // the turn it was sent in goes on
	// Recall: Turn was told that the prompt was taken back. With Resent it was
	// not told, because it is the same text sent again.
	Recall, Resent bool
}

func (d delivery) terminal() bool { return d.State == delivered || d.State == returned }

// The prompt and its handoff expire together. MOVE_LIMIT_MS in register.tsx
// gives the hook one more minute to respond before the mod returns the text.
const heldPromptLife = freshStartWindow

func (d delivery) expired(now time.Time) bool { return now.Sub(d.Created) > heldPromptLife }

// ended reports that the turn id came to its own end. Another plugin can refuse
// a submission after our hook let it through, and a background task's report
// runs a turn of its own, so only the same id proves anything.
func (f deliveryFacts) ended(turn string) bool { return f.Stopped && turn != "" && f.Turn == turn }

// ran reports proof that the model has the whole prompt and that the turn it
// was sent in is the one that ended or was answered.
func (d delivery) ran(f deliveryFacts) bool {
	return d.State == owned && (d.Written || d.Cut && f.Read) && (f.Answered || f.ended(d.Turn))
}

func (d delivery) returnReason(f deliveryFacts) string {
	reason := f.ReturnReason
	switch {
	case d.Digest != sha256.Sum256([]byte(d.Text)):
		return "The held prompt changed. Check the source file."
	case f.Cancel:
		reason = cancelledNotice
	case f.Submit && (d.Written || d.Cut) && !d.Automatic && (d.Turn != "" || d.Sent.IsZero()):
		// The fresh session already has the text, and this is its follow-up.
		// Without turn ids nothing can confirm it, so then it does expire.
	case d.expired(f.Now) && !f.Running:
		reason = "The held prompt expired. Prompt returned."
	}
	switch {
	case reason == "":
	case !d.Sent.IsZero():
		reason += " It was sent in session " + d.Destination + ". " + checkThere
	case d.modelMayHold():
		reason += " Session " + d.Destination + " already has its text. " + checkThere
	}
	return reason
}

// reconcile is pure. Supplying the same facts again must not enqueue, move,
// acknowledge or return a second copy. Only a changed record gets a version.
func reconcile(d delivery, f deliveryFacts) delivery {
	next := d
	reason := d.returnReason(f)
	switch {
	case d.State == delivered:
	case d.State == returned:
		next = d.afterReturn(f)
	case d.State == "":
		next.State = held
		next.Created = f.Now
	case d.ran(f):
		next.State = delivered
		next.Text = ""
	case f.Wrote:
		next.Written = d.Written || d.State == owned
	case reason != "":
		next.State = returned
		next.Reason = reason
		// When a turn ended and only the proof is missing, the model did the
		// work. Nothing was taken back from it, unless the person says so.
		next.Recalled = !f.Cancel && d.turnOver(f)
	case (d.State == held || d.State == approved) && f.ClearTo != "" && f.ClearTo != d.Source:
		next.State = cleared
		next.Destination = f.ClearTo
		next.Automatic = d.State == approved && f.Now.Sub(d.Changed) < approvalLease
	case d.State == approved && (f.Resume || f.Withdraw || f.Now.Sub(d.Changed) >= approvalLease):
		next.State = held
		next.Automatic = false
	case d.State == held && f.Approve && d.Automatic:
		next.State = approved
	case d.State == cleared && f.Owned:
		next.State = owned
		next.Claim = f.Claim
		next.Automatic = d.Automatic && !f.Resume
	case d.State == owned:
		next = d.inHand(f)
	}
	if next == d {
		return d
	}
	next.Version++
	next.Changed = f.Now
	return next
}

// afterReturn records who has heard that the prompt was taken back. The model
// has when the turn that told it ran, or when the prompt's own turn had ended. A
// resend needs no answer: it counts once it is in the conversation.
func (d delivery) afterReturn(f deliveryFacts) delivery {
	d.SeenBySource = d.SeenBySource || f.SeenBySource
	d.SeenByFresh = d.SeenByFresh || f.SeenByFresh
	told := d.Told && (f.Answered || f.Stopped && f.Turn == d.RecallTurn || d.Resent && f.Started)
	d.Recalled = d.Recalled || told || f.ended(d.Turn)
	if f.Recall {
		d.RecallTurn, d.Told, d.Resent = f.Turn, true, f.Resent
	}
	return d
}

func (d delivery) inHand(f deliveryFacts) delivery {
	if f.ClearTo != "" && f.ClearTo != d.Destination {
		d.State, d.From, d.Destination = cleared, d.Destination, f.ClearTo
		d.Automatic, d.Written, d.Cut, d.Sent, d.Turn, d.Ended = false, false, false, time.Time{}, "", false
		return d
	}
	if f.Resume || f.Manual {
		d.Automatic = false
	}
	if f.Attach {
		// An automatic prompt is first shown by its own submission.
		d.Attached, d.Written, d.Cut = d.Attached || !d.Automatic || f.Submit, false, f.Cut
	}
	d.Ended = d.turnOver(f)
	if f.Submit {
		d.Sent, d.Turn, d.Ended = f.Now, f.Turn, false
	}
	return d
}

var errDeliveryChanged = errors.New("delivery changed during recovery")

func advance(dir string, d delivery, f deliveryFacts) (delivery, error) {
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return d, err
	}
	defer unlock()
	return advanceLocked(dir, d, f)
}

// The source lock covers both version comparison and the atomic replacement.
func advanceLocked(dir string, d delivery, f deliveryFacts) (delivery, error) {
	current := loadDelivery(dir, d.Source, d.ID)
	if current.Version != d.Version || current.ID != "" && current != d {
		return current, errDeliveryChanged
	}
	if f.Now.IsZero() {
		f.Now = time.Now()
	}
	f.Now = f.Now.UTC().Round(0) // as it reads back, so the result compares equal
	next := reconcile(d, f)
	if next == d {
		d.dropCopy(dir) // a crash can have left it
		return d, nil
	}
	if !slices.Contains(deliveryTransitions[d.State], next.State) {
		return d, errors.New("invalid delivery transition")
	}
	if err := next.save(dir); err != nil {
		return d, err
	}
	next.dropCopy(dir)
	next.noteOutcome(dir)
	return next, nil
}

// noteOutcome tells the threshold event what became of the prompt. Whether the
// handoff was taken is in the handoffs log.
func (d delivery) noteOutcome(dir string) {
	switch d.State {
	case held:
		noteOutcome(dir, d.Source, d.Event, usage.OutcomeHeld, heldReason, d.Changed)
	case returned:
		noteOutcome(dir, d.Source, d.Event, usage.OutcomeReturned, d.Reason, d.Changed)
	}
}

// dropCopy removes the plain text of a finished prompt, so that nothing reads
// it and runs it.
func (d delivery) dropCopy(dir string) {
	if d.terminal() {
		_ = os.Remove(d.textPath(dir))
	}
}

func (d delivery) returnText() string {
	if d.Digest != sha256.Sum256([]byte(d.Text)) {
		return ""
	}
	return d.Text
}

func (d delivery) notice() string {
	if d.State != returned {
		return ""
	}
	return strings.TrimSpace(d.Reason + " " + strings.Join(strings.Fields(d.returnText()), " "))
}
