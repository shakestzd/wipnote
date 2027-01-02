package hooks

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/core/sessionmove"
	"github.com/shakestzd/wipnote/core/usage"
)

var switchHarness = procid.Harness

// The process identifies adjacent lifecycle events only. The session owns
// the delivery, even if it resumes in another process before clearing.
func previousSessionPath(dir string) string {
	id, ok := switchHarness()
	if !ok {
		return ""
	}
	return filepath.Join(usageStoreDir(dir), "usage", "previous-"+base64.RawURLEncoding.EncodeToString([]byte(id)))
}

func rememberSessionEnd(dir, sid, reason string) {
	path := previousSessionPath(dir)
	if path == "" {
		return
	}
	d := clearHead(dir, sid)
	if d.ID == "" {
		// This session was itself a destination: the next one takes its place.
		d, _ = findIncoming(dir, sid)
	}
	if reason != "clear" || d.ID == "" {
		_ = os.Remove(path)
		return
	}
	if err := filelock.WriteFileAtomic(path, []byte(d.Source+"\n"+d.ID+"\n"+sid), 0600); err != nil {
		LogError("clear-source", sid, err.Error())
	}
}

// readClearMarker returns the record that the clear just before this session
// was for, and the session that was cleared. The marker holds until another
// session ends in this process.
func readClearMarker(dir string) (delivery, string) {
	data, err := os.ReadFile(previousSessionPath(dir))
	if err != nil {
		return delivery{}, ""
	}
	parts := strings.Split(string(data), "\n")
	if len(parts) != 3 {
		return delivery{}, ""
	}
	return loadDelivery(dir, parts[0], parts[1]), parts[2]
}

// A cancellation can race the clear. Only requests already queued at
// cancellation belong to that clear. Later requests start a new queue.
func clearHead(dir, sid string) delivery {
	var cancelled delivery
	for _, d := range readDeliveries(dir, sid) {
		if !d.terminal() {
			if d.Created.Before(cancelled.Changed) {
				return cancelled
			}
			return d
		}
		if d.Reason == cancelledNotice && time.Since(d.Changed) < approvalLease {
			cancelled = d
		}
	}
	return cancelled
}

const unconfirmedClear = "Clear source unconfirmed. Prompt held."

// bind makes this session the destination of d. via names the cleared session
// when the marker led here, and "" when the index did. An empty result means
// that d is not for this session.
func (r *recovery) bind(d delivery, via string) (delivery, error) {
	if via != "" {
		note, ok := ReadSessionEndNote(r.dir, via)
		check := r.follow
		if !ok || note.Reason != "clear" || note.EndTime().Before(d.Created) {
			check = r.unconfirmed
		}
		next, err := check(d, via, note.TranscriptPath)
		if err != nil || next.ID == "" {
			return next, err
		}
		d = next
	}
	switch {
	case d.terminal():
		if err := writeIncoming(r.dir, r.sid, d); err != nil {
			return d, err
		}
	case d.Destination == "":
		if !claimDelivery(r.dir, d, r.sid) {
			return d, errDeliveryChanged
		}
		d = loadDelivery(r.dir, d.Source, d.ID)
	}
	if via != "" {
		_ = os.Remove(previousSessionPath(r.dir))
	}
	return d, nil
}

// unconfirmed handles a marker whose session has ended in another way since.
// The prompt may belong there now, so this session neither takes it nor refuses
// anything for it. It only says where the prompt is, until the person takes it
// back or it expires.
func (r *recovery) unconfirmed(d delivery, via, transcript string) (delivery, error) {
	next, err := advance(r.dir, d, r.withEvidence(d, transcript, deliveryFacts{Cancel: r.kept(d)}))
	switch {
	case err != nil || next.State == returned:
		return next, err
	case next.State == delivered:
		_ = os.Remove(previousSessionPath(r.dir))
		return delivery{}, nil
	}
	r.stuck(delivery{}, unconfirmedClear, false)
	r.notice("Your held prompt " + quoted(d.Text) + " has not run here. Resume session " + via + " to send it, or " + releaseNotice + ".")
	return delivery{}, nil
}

// follow moves a record on from a destination that was cleared in its turn.
// That session's own move is finished first, so the work goes hop by hop.
func (r *recovery) follow(d delivery, via, transcript string) (delivery, error) {
	if d.terminal() || d.Destination == "" || d.Destination == r.sid {
		return d, nil
	}
	if d.Destination != via {
		return delivery{}, nil
	}
	next, err := advance(r.dir, d, r.withEvidence(d, transcript, deliveryFacts{}))
	if err == nil && next.State == cleared {
		next, err = finishMove(r.dir, next, true)
	}
	switch {
	case err != nil:
		return d, err
	case next.State == delivered:
		_ = os.Remove(previousSessionPath(r.dir))
		return delivery{}, nil // it ran there, so this is an ordinary clear
	case next.State == cleared:
		r.stuck(next, moveFailed, false)
		return delivery{}, nil
	case next.State == returned:
		return next, nil
	}
	if err := writeIncoming(r.dir, r.sid, next); err != nil {
		return d, err
	}
	return advance(r.dir, next, deliveryFacts{Now: r.now, ClearTo: r.sid})
}

const incomingDeliveryFile = "incoming-delivery"

func writeIncoming(dir, to string, d delivery) error {
	return writeSessionFile(dir, to, incomingDeliveryFile, []byte(d.Source+"\n"+d.ID))
}

// workOwner is the session that took over the work of from, or "".
func workOwner(dir, from string) string {
	routes, err := sessionmove.Read(usageStoreDir(dir))
	if err != nil {
		LogError("work-owner", from, err.Error())
	}
	return routes[from].To
}

// switchHandoff is the handoff the move of d uses. A later ordinary handoff
// serves as well: the record itself says that a fresh start was asked for.
func switchHandoff(dir, from string) (rec handoffRecord, used time.Time) {
	newest, consumed := readHandoffLog(dir)
	if rec = newest[from]; rec.Session == "" {
		check := checkHandoff(dir, from, 0)
		saveHandoff(dir, from, check.item, check.body, 0, true)
		newest, consumed = readHandoffLog(dir)
		rec = newest[from]
	}
	rec.Fresh = true
	return rec, consumed[from]
}

// finishMove moves the work to the destination of d. The ownership receipt
// survives a crash between the move and our owned write.
func finishMove(dir string, d delivery, resume bool) (delivery, error) {
	if !canTakeClaims() {
		return d, nil
	}
	rec, used := switchHandoff(dir, d.mover())
	claim := ""
	if rec.Session != "" && used.Before(rec.Time) {
		claim, _ = consumeHandoff(dir, d.Destination, rec, false, time.Now())
		_, used = switchHandoff(dir, d.mover())
	}
	switch owner := workOwner(dir, d.mover()); {
	case owner != "" && owner != d.Destination:
		return advance(dir, d, deliveryFacts{ReturnReason: "Session " + owner + " already has this work. Prompt returned."})
	case owner == "" || used.Before(rec.Time):
		return d, nil
	}
	return advance(dir, d, deliveryFacts{Owned: true, Claim: claim, Resume: resume, Cancel: takenBack(dir, d, d.Destination)})
}

func handoffBrief(dir, from string) string {
	newest, _ := readHandoffLog(dir)
	data, _ := os.ReadFile(newest[from].Path)
	return clip(string(data), usageHandoffMax)
}

// handoffDue reports whether the session after the clear still has to get the
// handoff of a returned prompt.
func (r *recovery) handoffDue(d delivery) bool {
	newest, used := readHandoffLog(r.dir)
	rec := newest[d.mover()]
	return canTakeClaims() && !d.SeenByFresh && rec.Session != "" && rec.Session != r.sid && used[rec.Session].Before(rec.Time)
}

// takeHandoff gives this session the handoff although the prompt went back.
// The person typed the /clear that the held prompt asked for, so an expired
// prompt moves the work claim too.
func (r *recovery) takeHandoff(d delivery) {
	if !r.handoffDue(d) {
		if workOwner(r.dir, d.mover()) == r.sid && !d.Written && !d.SeenByFresh {
			r.fx.settled = true // moved, but the response with the brief was lost
			r.context(joinSessionStartContext(d.Claim, handoffBrief(r.dir, d.mover())))
		}
		return
	}
	rec, _ := switchHandoff(r.dir, d.mover())
	if d.expired(r.now) {
		rec.Time = r.now.UTC()
	}
	claim, brief := consumeHandoff(r.dir, r.sid, rec, false, r.now)
	if !usage.LoadConfig(r.dir).Handoff {
		brief = ""
	}
	r.fx.settled = true
	r.context(joinSessionStartContext(claim, brief))
}
