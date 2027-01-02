package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/sessionmove"
	"github.com/shakestzd/wipnote/core/usage"
)

type deliveryHook int

const (
	atStart deliveryHook = iota
	atPrompt
	atStop
	atOffer // the mod asks about a new prompt, before the prompt hook runs
	atPoll  // the mod asks about one record
)

// startGrace is how long a poll leaves a clear to its SessionStart hook, which
// can also give the model the handoff.
var startGrace = 10 * time.Second

type deliveryInput struct {
	at                 deliveryHook
	dir, sid           string
	prompt, transcript string
	resume, cleared    bool   // how this session started, at a start
	refusable          bool   // a prompt a person typed, without an attachment
	system             bool   // a prompt Claude Code sent itself
	source, id         string // the record a poll asks about
	now                time.Time
}

type recovery struct {
	deliveryInput
	fx deliveryEffects
}

// recoverDeliveries is the one way in, for every hook and for the mod. It finds
// each record this session has a part in, as source or as destination, brings
// it up to date and says what that means for the model and the person.
func recoverDeliveries(in deliveryInput) deliveryEffects {
	r := &recovery{deliveryInput: in}
	if in.at == atPoll {
		r.asFresh()
		if d := loadDelivery(in.dir, in.source, in.id); d.Destination == "" || in.sid == in.source {
			r.asSource(d)
		}
		return r.fx
	}
	for _, d := range readDeliveries(in.dir, in.sid) {
		r.asSource(d)
	}
	if in.at != atOffer {
		r.asFresh()
	}
	return r.fx
}

// asSource releases a prompt this session held. A bound record is no
// exception: its destination may never run again.
func (r *recovery) asSource(d delivery) {
	if d.ID == "" {
		return
	}
	next, err := advance(r.dir, d, deliveryFacts{Now: r.now, Resume: r.resume && d.Destination == "", Cancel: keptSession(r.dir, d.Source)})
	switch {
	case err != nil:
		LogError("recover-source", r.sid, err.Error())
	case next.State == returned:
		r.show(next, true)
	case next.terminal():
	case next.Destination != "":
		if r.resume {
			r.notice(next.awayNotice())
		}
	case r.resume, next.State != d.State && r.at != atOffer:
		r.notice(heldNotice)
	}
}

func (r *recovery) notice(text string) { r.fx.notice = joinSessionStartContext(r.fx.notice, text) }

// show gives a returned prompt to the person, in each session until a response
// with it was written there. With final unset more is still due for this record.
func (r *recovery) show(d delivery, final bool) {
	source := r.sid == d.Source
	if d.State != returned || source && d.SeenBySource || !source && d.SeenByFresh {
		return
	}
	seen := deliveryFacts{SeenBySource: source, SeenByFresh: !source}
	if source && (r.at == atPrompt || r.at == atOffer) && d.is(r.prompt) {
		_, _ = advance(r.dir, d, seen) // the person sent it again
		return
	}
	r.notice(d.notice())
	if text := d.returnText(); text != "" {
		r.fx.returned = append(r.fx.returned, text)
	}
	if final {
		r.fx.receipts = append(r.fx.receipts, deliveryReceipt{dir: r.dir, source: d.Source, id: d.ID, facts: seen})
	}
}

// asFresh continues the delivery bound, or about to be bound, to this session.
// Another hook or the poll can move the record first. Then it reads again.
func (r *recovery) asFresh() {
	before := r.fx
	for range 3 {
		r.fx = before
		d, via := r.find()
		if d.ID == "" {
			return
		}
		if err := r.step(d, via); !errors.Is(err, errDeliveryChanged) {
			if err != nil {
				LogError("recover-fresh", r.sid, err.Error())
				r.stuck(d, waitingNotice)
			}
			return
		}
	}
	r.stuck(delivery{}, waitingNotice)
}

func (r *recovery) find() (delivery, string) {
	if r.at != atPoll {
		d, via := findIncoming(r.dir, r.sid)
		if via != "" && r.at == atStart && !r.cleared {
			return delivery{}, "" // the marker is for the session its clear started
		}
		return d, via
	}
	if d := loadDelivery(r.dir, r.source, r.id); r.sid == r.source || d.Destination == r.sid {
		if r.sid == r.source {
			d = delivery{}
		}
		return d, ""
	}
	d, via := findIncoming(r.dir, r.sid)
	if d.ID != r.id {
		return delivery{}, ""
	}
	if via != "" {
		if note, ok := ReadSessionEndNote(r.dir, via); !ok || r.now.Sub(note.EndTime()) < startGrace {
			return delivery{}, ""
		}
	}
	return d, via
}

// open reports whether the fresh session still has something to do for d.
func (d delivery) open() bool {
	return d.ID != "" && (!d.terminal() || d.State == returned && !d.SeenByFresh)
}

// findIncoming looks up the record for a fresh session by every key a crash can
// leave: its own index, the ownership route to it, and the marker the cleared
// session left in this process. via is that cleared session when only the
// marker leads here.
func findIncoming(dir, sid string) (d delivery, via string) {
	if d = incomingDelivery(dir, sid); d.open() {
		return d, ""
	}
	routes, _ := sessionmove.Read(usageStoreDir(dir))
	for _, m := range routes {
		if m.To != sid {
			continue
		}
		for _, d = range readDeliveries(dir, m.From) {
			if d.Destination == sid && d.open() {
				return d, ""
			}
		}
	}
	d, via = readClearMarker(dir)
	if via == sid || d.Source == sid || !d.open() {
		return delivery{}, ""
	}
	return d, via
}

// step moves one record as far as the facts allow.
func (r *recovery) step(d delivery, via string) error {
	if via != "" || d.Destination == "" && !d.terminal() {
		bound, err := r.bind(d, via)
		if err != nil || bound.ID == "" {
			return err
		}
		d = bound
	}
	// A prompt that reaches an unclaimed clear first means that no mod is
	// moving it: the held text goes along with this prompt.
	resume := r.resume || via != "" && r.at == atPrompt && !d.is(r.prompt)
	follow := r.at == atPrompt && !r.system && d.State == owned && !d.Automatic && d.Written
	next, err := advance(r.dir, d, deliveryFacts{Now: r.now, Resume: resume, Stopped: r.at == atStop, Submit: follow,
		ModelAt: d.lastModelCall(r.transcript), Cancel: keptSession(r.dir, d.Source) || keptSession(r.dir, r.sid)})
	if err != nil {
		return err
	}
	if next.State == cleared {
		if next, err = finishMove(r.dir, next, resume); err != nil {
			return err
		}
	}
	if next.State == owned || next.State == returned {
		returnQueue(r.dir, next)
		r.showQueue(next)
	}
	switch next.State {
	case delivered:
		r.finished(next)
	case returned:
		r.giveUp(next)
	case cleared:
		r.stuck(next, moveFailed)
	case owned:
		return r.hand(d, next, follow)
	}
	return nil
}

func (r *recovery) showQueue(head delivery) {
	for _, d := range readDeliveries(r.dir, head.Source) {
		if !d.Created.Before(head.Created) {
			r.show(d, r.at != atStop || !r.handoffDue(d))
		}
	}
}

// lastModelCall is when the destination's model last answered, if that matters.
func (d delivery) lastModelCall(transcript string) time.Time {
	if d.Sent.IsZero() || transcript == "" {
		return time.Time{}
	}
	tail, err := usage.Tail(transcript, usage.DefaultTailBudget)
	if err != nil || !tail.Found {
		return time.Time{}
	}
	return tail.Last.Time
}

func (r *recovery) finished(d delivery) {
	_ = os.Remove(filepath.Join(sessionDirFor(r.dir, r.sid), "incoming-delivery"))
	if r.at == atPrompt && r.refusable && d.is(r.prompt) {
		r.fx.claimed = true
		r.fx.block = "This prompt already ran here. Send it once more to run it again."
	}
}

// giveUp ends a returned delivery here. The handoff outlives the prompt.
func (r *recovery) giveUp(d delivery) {
	if r.at == atPrompt && r.refusable && d.Automatic && d.is(r.prompt) && !d.SeenByFresh {
		r.fx.claimed = true // the mod submits it although it was taken back
		r.fx.block = d.notice()
		return
	}
	if r.at == atStart {
		r.context(d.Reason)
	}
	if r.at == atStart || r.at == atPrompt {
		r.takeHandoff(d)
	}
}

func (r *recovery) context(text string) { r.fx.context = joinSessionStartContext(r.fx.context, text) }

// stuck reports a delivery that cannot go on yet. Nothing was lost.
func (r *recovery) stuck(d delivery, why string) {
	r.fx.claimed, r.fx.settled = true, true
	r.notice(why)
	switch {
	case r.at == atStart:
		r.context(why)
	case r.at == atPrompt && r.refusable:
		r.fx.block = "Your held prompt " + quoted(d.Text) + " has not run, because the work has not moved to this session yet. Send this again to retry, or " + releaseNotice + "."
	}
}

// hand gives an owned prompt to the model, or says what it waits for.
func (r *recovery) hand(before, d delivery, follow bool) error {
	r.fx.claimed, r.fx.settled = true, true
	switch {
	case r.at == atStart:
		r.notice(d.movedNotice())
		if !d.Automatic {
			r.notice(followUpNotice)
		}
		return r.attach(d, deliveryFacts{Attach: true})
	case r.at != atPrompt:
		if before.State != owned && r.at == atStop {
			r.notice(d.movedNotice() + " " + followUpNotice)
		}
		return nil
	case r.system:
		return nil
	case d.Automatic && d.Sent.IsZero() && !d.is(r.prompt):
		if r.refusable {
			r.fx.block = "Your held prompt " + quoted(d.Text) + " has not been sent yet. Send that text to run it, or " + releaseNotice + "."
		}
		return nil
	case d.Automatic && !d.Sent.IsZero() && d.is(r.prompt):
		r.fx.block = "This prompt was just sent here and its turn is not confirmed. Send it once more to run it again."
		_, err := advance(r.dir, d, deliveryFacts{Now: r.now, Manual: true})
		return err
	case d.Written && before.Sent.IsZero(): // the session start gave the model everything
		if follow {
			return nil
		}
		_, err := advance(r.dir, d, deliveryFacts{Now: r.now, Submit: true})
		return err
	}
	return r.attach(d, deliveryFacts{Attach: true, Submit: true})
}

// attach puts the prompt in this response. The record keeps the text and
// expects the response to be written.
func (r *recovery) attach(d delivery, f deliveryFacts) error {
	f.Now = r.now
	next, err := advance(r.dir, d, f)
	if err != nil {
		return err
	}
	waiting := d.Automatic && d.Sent.IsZero() // the submission itself is the prompt
	r.context(d.forModel(r.dir, handoffBrief(r.dir, d.mover()), r.at == atStart, !waiting))
	r.fx.receipts = append(r.fx.receipts, deliveryReceipt{dir: r.dir, source: d.Source, id: d.ID, version: next.Version, facts: deliveryFacts{Wrote: true}})
	return nil
}
