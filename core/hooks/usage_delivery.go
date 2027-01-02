package hooks

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/shakestzd/wipnote/core/filelock"
)

// Each delivery belongs to a source session. Its file remains the receipt
// after the destination accepts the prompt, with the original text removed.
type delivery struct {
	ID, Source, Destination, Transcript string
	Text, State, Reason                 string
	Created, Changed                    time.Time
	Version                             uint64
	Digest                              [32]byte
	Automatic                           bool
}

func deliveryDir(dir, sid string) string {
	return filepath.Join(sessionDirFor(dir, sid), "deliveries")
}

func deliveryLock(dir, sid string) (func(), error) {
	if sessionDirFor(dir, sid) == "" {
		return nil, errors.New("missing source session")
	}
	folder := deliveryDir(dir, sid)
	if err := os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}
	return filelock.GuardStrict(filepath.Join(folder, "queue"))
}

func (d delivery) save(dir string) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return filelock.WriteFileAtomic(filepath.Join(deliveryDir(dir, d.Source), d.ID+".json"), data, 0600)
}

func loadDelivery(dir, source, id string) delivery {
	if sessionDirFor(dir, source) == "" || uuid.Validate(id) != nil {
		return delivery{}
	}
	data, err := os.ReadFile(filepath.Join(deliveryDir(dir, source), id+".json"))
	var d delivery
	if err != nil || json.Unmarshal(data, &d) != nil || d.ID != id || d.Source != source {
		return delivery{}
	}
	return d
}

func readDeliveries(dir, source string) []delivery {
	if sessionDirFor(dir, source) == "" {
		return nil
	}
	files, _ := os.ReadDir(deliveryDir(dir, source))
	var ds []delivery
	for _, f := range files {
		name := f.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		d := loadDelivery(dir, source, name[:len(name)-5])
		if d.ID != "" {
			ds = append(ds, d)
		}
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i].Created.Before(ds[j].Created) })
	return ds
}

func activeDelivery(dir, source string) delivery {
	if queue := pendingDeliveries(dir, source); len(queue) > 0 {
		return queue[0]
	}
	return delivery{}
}

func pendingDeliveries(dir, source string) []delivery {
	var queue []delivery
	for _, d := range readDeliveries(dir, source) {
		if !d.terminal() {
			queue = append(queue, d)
		}
	}
	return queue
}

func (d delivery) enqueue(dir string) SwitchDecision {
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return leave("Could not lock the handoff. Continuing here.")
	}
	defer unlock()
	first := activeDelivery(dir, d.Source)
	if first.Destination != "" {
		return SwitchDecision{Action: held, Notice: "Work moved to " + first.Destination + "."}
	}
	if _, err = advanceLocked(dir, d, deliveryFacts{}); err != nil {
		return leave("Could not hold this prompt. Continuing here.")
	}
	if first.ID != "" {
		return SwitchDecision{Action: held, ID: d.ID, Notice: "A prompt is already held. This prompt was saved separately. " + heldNotice}
	}
	return SwitchDecision{ID: d.ID}
}

// A destination index is a recovery hint. Only the source record may
// authorize delivery. Persist the index before binding the destination.
func claimDelivery(dir string, d delivery, to string) bool {
	if !usableSessionID(to) || to == d.Source {
		return false
	}
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return false
	}
	defer unlock()
	if current := loadDelivery(dir, d.Source, d.ID); current != d || d.Destination != "" {
		return false
	}
	if err = writeSessionFile(dir, to, "incoming-delivery", []byte(d.Source+"\n"+d.ID)); err != nil {
		return false
	}
	next, err := advanceLocked(dir, d, deliveryFacts{ClearTo: to, Cancel: keptSession(dir, d.Source) || d.State == approved && len(pendingDeliveries(dir, d.Source)) > 1})
	return err == nil && (next.State == cleared || next.State == returned)
}

// Give the person the other requests as text. Never silently run them as
// later turns. A retry after interruption finds only unfinished entries.
func returnQueue(dir string, head delivery) string {
	var notes []string
	for _, d := range pendingDeliveries(dir, head.Source) {
		if d.ID == head.ID || d.Created.Before(head.Created) {
			continue
		}
		next, err := advance(dir, d, deliveryFacts{ReturnReason: queuedNotice})
		if err != nil {
			LogError("return-queue", head.Source, err.Error())
			continue
		}
		notes = append(notes, next.notice())
	}
	return joinSessionStartContext(notes...)
}

func DeliveryStatus(dir, sid, source, id string) SwitchDecision {
	deadline := time.Now().Add(5 * time.Second)
	for {
		d := loadDelivery(dir, source, id)
		if d.ID == "" || d.Destination != "" && d.Destination != sid {
			return SwitchDecision{Action: "done"}
		}
		var notice string
		if d.Destination == sid && d.State == cleared {
			result := &HookResult{}
			recoverIncoming(dir, sid, false, result)
			d = loadDelivery(dir, source, id)
			notice = result.SystemMessage
		} else if !d.terminal() {
			d, _ = advance(dir, d, deliveryFacts{Cancel: keptSession(dir, source)})
		}
		switch d.State {
		case returned:
			return SwitchDecision{Action: returned, ID: id, Prompt: d.returnText(), Notice: d.Reason}
		case delivered:
			return SwitchDecision{Action: "done"}
		case owned:
			if !d.Automatic {
				return SwitchDecision{Action: "done"}
			}
			return SwitchDecision{Action: "claimed", ID: id, Prompt: d.Text}
		case held:
			return SwitchDecision{Action: "manual", Notice: heldNotice}
		}
		if sid == source || time.Now().After(deadline) || notice != "" {
			if notice == "" {
				notice = waitingNotice
			}
			return SwitchDecision{Action: "waiting", Notice: notice}
		}
		time.Sleep(50 * time.Millisecond)
	}
}
