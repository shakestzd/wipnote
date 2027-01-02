package cloud

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// owner is the command that a run depends on: the one that starts it, and for a
// one-shot run the one that waits for it. It lies beside the runs, in a file that
// no commit holds, because a process id means nothing on another computer.
type owner struct {
	Process string `json:"process"`
	Host    string `json:"host"`
	OneShot bool   `json:"one_shot,omitempty"`
}

// life is what is known about a run's owner.
type life int

const (
	ownerUnknown life = iota // it has none, or this computer cannot tell
	ownerAlive
	ownerDead
)

func (svc *Service) ownerFile(id string) string {
	return filepath.Join(svc.Deps.Store.Root(), "cloud-owners", id+".json")
}

// own makes this process the owner of run id.
func (svc *Service) own(id string, oneShot bool) error {
	process, ok := procid.Self()
	host, err := os.Hostname()
	if !ok || err != nil {
		return nil // nobody can judge it, and a person stops the run
	}
	data, err := json.Marshal(owner{process, host, oneShot})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(svc.ownerFile(id)), 0o700); err != nil {
		return err
	}
	return filelock.WriteFileAtomic(svc.ownerFile(id), data, 0o600)
}

func (svc *Service) disown(id string) { _ = os.Remove(svc.ownerFile(id)) }

func (svc *Service) ownerOf(id string) (owner, life) {
	var o owner
	data, err := os.ReadFile(svc.ownerFile(id))
	if err != nil || json.Unmarshal(data, &o) != nil {
		return o, ownerUnknown
	}
	if host, err := os.Hostname(); err != nil || host != o.Host {
		return o, ownerUnknown
	}
	if procid.Alive(o.Process) {
		return o, ownerAlive
	}
	return o, ownerDead
}

func (svc *Service) ownerLives(id string) bool {
	_, l := svc.ownerOf(id)
	return l == ownerAlive
}

// releaseDead closes a one-shot run whose command was killed: nobody else reads
// its answer or stops it. It reports whether it did.
func (svc *Service) releaseDead(r delegationledger.Record) (bool, error) {
	o, life := svc.ownerOf(r.ID)
	if life != ownerDead || !o.OneShot {
		return false, nil
	}
	if _, err := svc.Deps.Store.Run(r.ID); err == nil {
		if _, err := svc.adapter(r.Harness).Halt(r.ID); err != nil {
			return false, err
		}
	}
	code := 1
	err := svc.withTurnLock(r.ID, func() error {
		_, err := svc.Deps.Ledger.CloseIfOpen(r.ID, delegationledger.CloseInfo{Exit: &code, Reason: delegationledger.EndGone})
		return err
	})
	if err != nil {
		return false, err
	}
	svc.disown(r.ID)
	return true, nil
}

// releaseAllDead frees the slots that killed commands hold. One that cannot be
// freed still counts.
func (svc *Service) releaseAllDead() {
	rows, err := svc.Deps.Ledger.ReadAll()
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.IsOpen() && r.Mode == delegationledger.ModeCloud {
			_, _ = svc.releaseDead(r)
		}
	}
}

const (
	textReleased   = "the command that waited for this run was stopped, so its slot is released. The cloud session may still run"
	textNotStarted = "the start was stopped before it made a session. Release the slot with delegate stop"
)

// lookAtStart answers for a run whose command was killed or that has no record
// yet. ok is false for every other run.
func (svc *Service) lookAtStart(r delegationledger.Record) (outcome, detail string, ok bool) {
	released, err := svc.releaseDead(r)
	if err != nil {
		return session.OutcomeBlocked, err.Error(), true
	}
	if released {
		return session.OutcomeGone, textReleased, true
	}
	run, err := svc.Deps.Store.Run(r.ID)
	_, life := svc.ownerOf(r.ID)
	if err == nil {
		_, err = load(run)
		if life == ownerUnknown && missing(err) {
			life = ownerDead // a run folder on this computer, and no command that fills it
		}
	}
	if err == nil || life == ownerUnknown {
		return "", "", false
	}
	if life == ownerAlive {
		return "", "the worker is being started", true
	}
	return session.OutcomeGone, textNotStarted, true
}

// missing reports an error that says a record does not exist.
func missing(err error) bool { return errors.Is(err, os.ErrNotExist) }
