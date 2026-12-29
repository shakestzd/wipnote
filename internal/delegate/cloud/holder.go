package cloud

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// ErrCloneBusy refuses a start while an earlier one may still need the clone.
var ErrCloneBusy = errors.New("cloud: another start may still use the project's clone")

// holders is the folder with one empty file, named by its run, for each start
// that has not reached a final state. A start that waits for the person holds
// no lock any more, but claude reads the branch only after the answer. Each run
// has a file of its own, so a look that ends one never drops another's hold.
func (c clone) holders() string { return c.dir + ".starts" }

func (c clone) hold(runID string) error {
	if err := os.MkdirAll(c.holders(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.holders(), runID), nil, 0o600)
}

func (c clone) free(runID string) error {
	err := os.Remove(filepath.Join(c.holders(), runID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// refuseBusy looks at every start that holds the clone. Only a final state frees
// it: a run that cannot be read may still have a claude at work.
func (c *Claude) refuseBusy(ctx context.Context, cl clone) error {
	entries, err := os.ReadDir(cl.holders())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		id := e.Name()
		if !runstore.ValidRunID(id) {
			continue // not a hold, such as a file manager's own
		}
		s, err := c.Look(ctx, id) // a final state frees the clone
		if err == nil && s.State.ended() {
			continue
		}
		why := "is " + string(s.State) + " in pane " + s.Pane
		if err != nil {
			why = "cannot be looked at (" + err.Error() + ")"
		}
		return fmt.Errorf("%w: run %s %s. Answer its prompt or close its pane, then start again. When no pane of that run is open any more, remove %s",
			ErrCloneBusy, id, why, filepath.Join(cl.holders(), id))
	}
	return nil
}
