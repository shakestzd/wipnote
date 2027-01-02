package hooks

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/procid"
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
	if reason != "clear" || d.ID == "" {
		_ = os.Remove(path)
		return
	}
	if err := filelock.WriteFileAtomic(path, []byte(sid+"\n"+d.ID), 0600); err != nil {
		LogError("clear-source", sid, err.Error())
	}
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

func recoverSource(dir, sid string, resume bool) string {
	var notes []string
	ds := readDeliveries(dir, sid)
	for i, d := range ds {
		if d.terminal() {
			if resume && i == len(ds)-1 && d.State == returned {
				notes = append(notes, d.notice())
			}
			continue
		}
		if d.Destination != "" {
			continue
		}
		next, err := advance(dir, d, deliveryFacts{Resume: resume, Cancel: keptSession(dir, sid)})
		if err != nil {
			continue
		}
		if next.State == returned {
			notes = append(notes, next.notice())
		} else if resume || next.State != d.State {
			notes = append(notes, heldNotice)
		}
	}
	return joinSessionStartContext(notes...)
}

func clearSwitch(dir, sid string, now time.Time, result *HookResult) (string, bool) {
	path := previousSessionPath(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	source, id, _ := strings.Cut(string(data), "\n")
	d := loadDelivery(dir, source, id)
	if d.ID == "" || sid == source || d.Destination != "" && d.Destination != sid {
		return "", true
	}
	note, ok := ReadSessionEndNote(dir, source)
	newest, _ := readHandoffLog(dir)
	if !ok || note.Reason != "clear" || note.EndTime().Before(d.Created) || now.Sub(note.EndTime()) > clearPickupWindow || !newest[source].Fresh {
		return reportDelivery(result, "Clear source unconfirmed. Prompt held."), true
	}
	if d.Destination == "" && !claimDelivery(dir, d, sid) {
		return reportDelivery(result, waitingNotice), true
	}
	_ = os.Remove(path)
	return recoverIncoming(dir, sid, false, result), true
}

func reportDelivery(result *HookResult, note string) string {
	result.SystemMessage = joinSessionStartContext(result.SystemMessage, note)
	return note
}

func recoverIncoming(dir, sid string, resume bool, result *HookResult) string {
	d := incomingDelivery(dir, sid)
	if d.ID == "" || d.State == delivered {
		return ""
	}
	if d.Destination == "" && !d.terminal() {
		if !claimDelivery(dir, d, sid) {
			return reportDelivery(result, waitingNotice)
		}
		d = incomingDelivery(dir, sid)
	}
	next, err := advance(dir, d, deliveryFacts{Resume: resume, Cancel: keptSession(dir, d.Source)})
	if err != nil {
		return reportDelivery(result, waitingNotice)
	}
	d = next
	var brief string
	if d.State == cleared {
		d, brief = resumeMove(dir, sid, d, resume)
		if d.State == cleared {
			return reportDelivery(result, moveFailed)
		}
	}
	reportDelivery(result, returnQueue(dir, d))
	if d.State == returned {
		reportDelivery(result, d.notice())
		_ = os.Remove(filepath.Join(sessionDirFor(dir, sid), "incoming-delivery"))
		return d.Reason
	}
	if d.State != owned {
		return ""
	}
	notice := "Work moved from " + d.Source + " to " + sid + "."
	if !d.Automatic {
		notice += " Send a follow-up to start the turn."
		reportDelivery(result, notice)
		notice += "\nUser prompt:\n" + d.Text
	}
	return joinSessionStartContext(brief, notice)
}

// The ownership receipt survives a crash between the move and our owned write.
func resumeMove(dir, sid string, d delivery, resume bool) (delivery, string) {
	if !canTakeClaims() || d.Destination != sid {
		return d, ""
	}
	newest, used := readHandoffLog(dir)
	rec := newest[d.Source]
	if !rec.Fresh {
		return d, ""
	}
	var claim, brief string
	if used[d.Source].Before(rec.Time) {
		claim, brief = consumeHandoff(dir, sid, rec, false, time.Now())
		_, used = readHandoffLog(dir)
	} else {
		data, _ := os.ReadFile(rec.Path)
		brief = clip(string(data), usageHandoffMax)
	}
	_, destination := sessionSwitchFor(dir, d.Source)
	if destination != sid || used[d.Source].Before(rec.Time) {
		return d, ""
	}
	next, err := advance(dir, d, deliveryFacts{Owned: true, Resume: resume, Cancel: keptSession(dir, d.Source)})
	if err != nil {
		return next, ""
	}
	return next, joinSessionStartContext(claim, brief)
}
