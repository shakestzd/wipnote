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
// An owned self-edge restores manual follow-up when the mod has restarted.
var deliveryTransitions = map[string][]string{
	"":        {held},
	held:      {approved, cleared, returned},
	approved:  {held, cleared, returned},
	cleared:   {owned, returned},
	owned:     {owned, delivered, returned},
	delivered: nil,
	returned:  nil,
}

type deliveryFacts struct {
	Now                                              time.Time
	ClearTo, ReturnReason                            string
	Approve, Cancel, Withdraw, Resume, Owned, Accept bool
}

func (d delivery) terminal() bool { return d.State == delivered || d.State == returned }

func (d delivery) returnReason(f deliveryFacts) string {
	switch {
	case d.Digest != sha256.Sum256([]byte(d.Text)):
		return "The held prompt changed. Check the source file."
	case f.Now.Sub(d.Created) > freshStartWindow:
		return "The held prompt expired. Prompt returned."
	case f.Cancel:
		return cancelledNotice
	default:
		return f.ReturnReason
	}
}

// reconcile is pure. Supplying the same facts again must not enqueue, move,
// acknowledge or return a second copy. Only a changed record gets a version.
func reconcile(d delivery, f deliveryFacts) delivery {
	if d.terminal() {
		return d
	}
	next := d
	reason := d.returnReason(f)
	switch {
	case d.State == "":
		next.State = held
		next.Created = f.Now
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
		next.Automatic = d.Automatic && !f.Resume
	case d.State == owned && f.Accept:
		next.State = delivered
		next.Text = ""
	case d.State == owned && f.Resume:
		next.Automatic = false
	}
	if next == d {
		return d
	}
	next.Version++
	next.Changed = f.Now
	return next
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
		f.Now = time.Now().UTC()
	}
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
