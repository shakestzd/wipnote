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
// after the destination accepts the prompt, with the original text removed.
type delivery struct {
	ID, Source, Destination, Transcript string
	Text, State, Failure                string
	Created                             time.Time
	Digest                              [32]byte
	Approved, Cancelled, Automatic      bool
}

const (
	held          = "held"
	claimed       = "claimed"
	delivered     = "delivered"
	expiredNotice = "The held prompt expired. Review it in the source session before resending."
	waitingNotice = "Prompt held. Waiting for ownership before submitting."
	moveFailed    = "Ownership transfer failed. The prompt is still held in the source session."
)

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
	for _, d := range readDeliveries(dir, source) {
		if d.State != delivered {
			return d
		}
	}
	return delivery{}
}

func (d delivery) problem() string {
	if time.Since(d.Created) > freshStartWindow {
		return expiredNotice
	}
	if sha256.Sum256([]byte(d.Text)) != d.Digest {
		return "The held prompt changed. Delivery stopped."
	}
	return d.Failure
}

func (d delivery) enqueue(dir string) SwitchDecision {
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return leave("Could not lock the handoff. Continuing here.")
	}
	defer unlock()
	first := activeDelivery(dir, d.Source)
	if first.ID != "" {
		first.Cancelled = true
		first.Approved = false
		if err := first.save(dir); err != nil {
			return leave("Could not update the held prompt.")
		}
		d.Cancelled = true
	}
	d.Created = time.Now().UTC()
	if err := d.save(dir); err != nil {
		return leave("Could not hold this prompt. Continuing here.")
	}
	if first.ID != "" {
		note := "A prompt is already waiting. This prompt was saved separately. " + heldNotice
		if msg := first.problem(); msg != "" {
			note = msg + " This prompt was saved separately."
		}
		return SwitchDecision{Action: "held", ID: d.ID, Notice: note}
	}
	return SwitchDecision{ID: d.ID}
}

func claimDelivery(dir string, expected delivery, to string) bool {
	unlock, err := deliveryLock(dir, expected.Source)
	if err != nil {
		return false
	}
	defer unlock()
	d := loadDelivery(dir, expected.Source, expected.ID)
	if d.State != held || d.problem() != "" || d.Source == to || !usableSessionID(to) {
		return false
	}
	d.State, d.Destination = claimed, to
	// The pointer alone grants nothing. Readers also check the atomic receipt.
	if err := writeSessionFile(dir, to, "incoming-delivery", []byte(d.Source+"\n"+d.ID)); err != nil {
		return false
	}
	return d.save(dir) == nil
}

func (d delivery) accept(dir string) bool {
	unlock, err := deliveryLock(dir, d.Source)
	if err != nil {
		return false
	}
	defer unlock()
	current := loadDelivery(dir, d.Source, d.ID)
	if current.State != claimed || current.Destination != d.Destination || current.problem() != "" {
		return false
	}
	current.State, current.Text = delivered, ""
	return current.save(dir) == nil
}

// DeliveryStatus waits only for this clear. A timeout is not an empty receipt.
func DeliveryStatus(dir, sid, source, id string) SwitchDecision {
	deadline := time.Now().Add(5 * time.Second)
	for {
		d := loadDelivery(dir, source, id)
		if d.ID == "" || d.Source == sid || d.State == delivered || d.Destination != "" && d.Destination != sid {
			return SwitchDecision{Action: "done"}
		}
		if msg := d.problem(); msg != "" {
			return SwitchDecision{Action: "failed", Notice: msg}
		}
		if d.State == claimed {
			if !d.Approved {
				return SwitchDecision{Action: "done"}
			}
			return SwitchDecision{Action: claimed, ID: d.ID, Prompt: d.Text}
		}
		if !time.Now().Before(deadline) {
			return SwitchDecision{Action: "waiting", Notice: waitingNotice}
		}
		time.Sleep(50 * time.Millisecond)
	}
}
