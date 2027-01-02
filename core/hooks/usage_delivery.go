package hooks

import (
	"crypto/sha256"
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
// after the prompt ran, with the original text removed. The text stays until
// a later hook proves that, so a lost response is attached again.
type delivery struct {
	ID, Source, Destination, Transcript string
	// From is a destination that was cleared in turn: the work moves from
	// there to Destination. Empty means from Source.
	From string
	// Event is the threshold event of Source that the prompt was held in.
	Event               string
	Text, State, Reason string
	// Claim tells the destination which work item claims it took over.
	Claim            string
	Created, Changed time.Time
	Version          uint64
	Digest           [32]byte
	Automatic        bool
	// Attached: a response was built with the text and handoff in it.
	// Written: the last such response reached stdout. Sent: a prompt hook let
	// a submission with the text through.
	// Turn: the id of that submission. Only evidence of this turn confirms it.
	// Cut: the last response held only the start of a long text.
	Attached, Written, Cut    bool
	Sent                      time.Time
	Turn                      string
	Ended                     bool // that turn stopped, which alone proves nothing
	SeenBySource, SeenByFresh bool // a returned prompt was shown there
	// Told: a turn was told that the prompt was taken back, or with Resent was
	// the same text sent again. RecallTurn is the last such turn, and its id can
	// be unknown. Recalled: that turn ran, so the model knows.
	RecallTurn             string
	Told, Resent, Recalled bool
}

func (d delivery) mover() string {
	if d.From != "" {
		return d.From
	}
	return d.Source
}

func (d delivery) is(prompt string) bool { return sha256.Sum256([]byte(prompt)) == d.Digest }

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
	return filelock.WriteFileAtomic(d.path(dir), data, 0600)
}

func (d delivery) path(dir string) string {
	return filepath.Join(deliveryDir(dir, d.Source), d.ID+".json")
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
	d.Event = openEvent(dir, d.Source)
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return leave("Could not lock the handoff. Continuing here.")
	}
	defer unlock()
	first := activeDelivery(dir, d.Source)
	if first.Destination != "" && first.mayBlock(time.Now()) {
		return SwitchDecision{Action: held, Notice: first.awayNotice()}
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

// returnQueue ends the other requests of this clear. They are shown as text,
// never run as surprise turns. A retry finds only unfinished entries.
func returnQueue(dir string, head delivery) {
	for _, d := range pendingDeliveries(dir, head.Source) {
		if d.ID == head.ID || d.Created.Before(head.Created) {
			continue
		}
		if _, err := advance(dir, d, deliveryFacts{ReturnReason: queuedNotice}); err != nil {
			LogError("return-queue", head.Source, err.Error())
		}
	}
}

// DeliveryStatus is the mod's poll. It waits a little for a move in progress.
func DeliveryStatus(dir, sid, source, id string) SwitchDecision {
	deadline := time.Now().Add(5 * time.Second)
	for {
		in := deliveryInput{at: atPoll, dir: dir, sid: sid, source: source, id: id, now: time.Now()}
		answer := recoverDeliveries(in).answer(in)
		if answer.Action != "waiting" || answer.Notice != waitingNotice || sid == source || time.Now().After(deadline) {
			return answer
		}
		time.Sleep(50 * time.Millisecond)
	}
}
