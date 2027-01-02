package hooks

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"time"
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
	Now, ModelAt                             time.Time // ModelAt: the destination's last model call
	ClearTo, ReturnReason, Claim             string
	Approve, Cancel, Withdraw, Resume, Owned bool
	Attach, Submit, Manual, Wrote, Stopped   bool
	SeenBySource, SeenByFresh                bool
}

func (d delivery) terminal() bool { return d.State == delivered || d.State == returned }

func (d delivery) expired(now time.Time) bool { return now.Sub(d.Created) > freshStartWindow }

// ran reports proof that the prompt reached a turn: a submission carried it,
// that response was written, and then a turn ended or the model answered.
// Another plugin can still refuse a submission, so writing alone proves nothing.
func (d delivery) ran(f deliveryFacts) bool {
	return d.State == owned && d.Written && !d.Sent.IsZero() && (f.Stopped || f.ModelAt.After(d.Sent))
}

func (d delivery) returnReason(f deliveryFacts) string {
	reason := f.ReturnReason
	switch {
	case d.Digest != sha256.Sum256([]byte(d.Text)):
		return "The held prompt changed. Check the source file."
	case f.Submit && d.Written && !d.Automatic:
		return "" // the fresh session already has the text, and this is its follow-up
	case d.expired(f.Now):
		reason = "The held prompt expired. Prompt returned."
	case f.Cancel:
		reason = cancelledNotice
	}
	if reason != "" && !d.Sent.IsZero() {
		reason += " It was sent in session " + d.Destination + ". Check there before you send it again."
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
		next.SeenBySource = d.SeenBySource || f.SeenBySource
		next.SeenByFresh = d.SeenByFresh || f.SeenByFresh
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

func (d delivery) inHand(f deliveryFacts) delivery {
	if f.ClearTo != "" && f.ClearTo != d.Destination {
		d.State, d.From, d.Destination = cleared, d.Destination, f.ClearTo
		d.Automatic, d.Written, d.Sent = false, false, time.Time{}
		return d
	}
	if f.Resume || f.Manual {
		d.Automatic = false
	}
	if f.Attach {
		// An automatic prompt is first shown by its own submission.
		d.Attached, d.Written = d.Attached || !d.Automatic || f.Submit, false
	}
	if f.Submit {
		d.Sent = f.Now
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
		return d, nil
	}
	if !slices.Contains(deliveryTransitions[d.State], next.State) {
		return d, errors.New("invalid delivery transition")
	}
	if err := next.save(dir); err != nil {
		return d, err
	}
	return next, nil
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
