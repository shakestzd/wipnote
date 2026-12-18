package session

import (
	"fmt"
	"os"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// HoldWorktrees takes the worktrees lock of the run store, for a caller
// outside this package that removes a worktree.
func HoldWorktrees(store *runstore.Store) (release func(), err error) {
	if err := os.MkdirAll(store.Root(), 0o700); err != nil {
		return nil, fmt.Errorf("run store: %w", err)
	}
	return holdWorktrees(Deps{Store: store})
}
