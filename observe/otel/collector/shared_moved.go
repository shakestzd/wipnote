package collector

import (
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/paths"
)

// A project's store can move to the app store while a shared collector and
// its launchers run (feat-b153fe64). Each of them resolved the project folder
// once, at its start. These helpers let them follow the store.

// MovedProjectDir is the folder whose .wipnote/ serves projectDir now: the
// moved store's root in the app store, or projectDir when the store did not
// move. A variable so a test can name the new folder.
var MovedProjectDir = func(projectDir string) string {
	return filepath.Dir(paths.MovedStoreDir(filepath.Join(projectDir, ".wipnote")))
}

// AdoptSharedRecord carries the shared collector lease from the project folder
// from to the folder to, when to names no collector yet and from names a live
// one. The collector, each launcher and the move itself call it, in any order.
// A launch after the move then finds the running collector on its port and
// starts no second one. It reports whether to names a collector afterwards.
func AdoptSharedRecord(from, to string) bool {
	unlock, err := lockShared(to)
	if err != nil {
		return false
	}
	defer unlock()
	if _, err := ReadSharedRecord(to); err == nil {
		return true
	}
	rec, err := ReadSharedRecord(from)
	if err != nil || !PIDAlive(rec.PID) || writeSharedRecord(to, rec) != nil {
		return false
	}
	_ = os.Remove(SharedLeasePath(from))
	return true
}
