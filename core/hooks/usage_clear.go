package hooks

import (
	"encoding/base64"
	"os"
	"path/filepath"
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
	if reason != "clear" || activeDelivery(dir, sid).ID == "" {
		_ = os.Remove(path)
		return
	}
	if err := filelock.WriteFileAtomic(path, []byte(sid), 0600); err != nil {
		LogError("clear-source", sid, err.Error())
	}
}

func clearSwitch(dir, sid string, now time.Time, result *HookResult) (string, bool) {
	report := func(text string) (string, bool) {
		result.SystemMessage = joinSessionStartContext(result.SystemMessage, text)
		return text, true
	}
	path := previousSessionPath(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	source := string(data)
	if err := os.Remove(path); err != nil {
		return report(waitingNotice)
	}
	d := activeDelivery(dir, source)
	if d.State != held || sid == source || keptSession(dir, source) {
		return "", true
	}
	if msg := d.problem(); msg != "" {
		return report(msg)
	}
	note, ok := ReadSessionEndNote(dir, source)
	newest, _ := readHandoffLog(dir)
	rec := newest[source]
	if !ok || note.Reason != "clear" || note.EndTime().Before(d.Created) || now.Sub(note.EndTime()) > clearPickupWindow || !rec.Fresh {
		return report("Clear source unconfirmed. Prompt held.")
	}
	if !canTakeClaims() {
		return report(d.failMove(dir))
	}
	claim, brief := consumeHandoff(dir, sid, rec, false, now)
	_, destination := sessionSwitchFor(dir, source)
	_, consumed := readHandoffLog(dir)
	if destination != sid || consumed[source].Before(rec.Time) {
		return report(d.failMove(dir))
	}
	if !claimDelivery(dir, d, sid) {
		return report("Could not claim the held prompt.")
	}
	notice := "Work moved from " + source + " to " + sid + "."
	if !d.Approved {
		notice += " Send a follow-up to start the turn."
		result.SystemMessage = joinSessionStartContext(result.SystemMessage, notice)
		notice += "\nUser prompt:\n" + d.Text
	}
	return joinSessionStartContext(claim, brief, notice), true
}

func (d delivery) failMove(dir string) string {
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return moveFailed
	}
	defer unlock()
	current := loadDelivery(dir, d.Source, d.ID)
	if current.State == held {
		current.Failure = moveFailed
		if err := current.save(dir); err != nil {
			LogError("clear-failure", d.Source, err.Error())
		}
	}
	return moveFailed
}
