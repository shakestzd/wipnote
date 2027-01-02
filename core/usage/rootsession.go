package usage

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// A root session is a top-level session that the store does not know as a
// delegate worker's. This file holds the one meaning of it: every figure asks
// isRoot.

// RootExceptions are the sessions that count as root by mistake: nothing in the
// store tells them from a person's session. The report prints this list, and
// docs/design/fresh-start.md holds the same lines.
var RootExceptions = []string{
	"a headless run (`claude -p`) that no delegate run started",
	"a worker that another project's store started in this project",
	"a harness that a worker started, once its run folder is swept, 7 days after the run ended",
}

// delegates are the session ids that run inside a delegate worker.
type delegates map[string]bool

func (d delegates) isRoot(session string) bool { return !d[session] }

// delegates joins what the store's records say with what the hooks wrote on
// each threshold event (its root field).
func (l FreshLog) delegates() delegates {
	known := delegates{}
	maps.Copy(known, l.Delegates)
	for _, r := range l.Thresholds {
		if !r.Root {
			known[r.Session] = true
		}
	}
	return known
}

// readDelegates returns the worker sessions in the delegation ledger, and the
// sessions whose hooks wrote into a run folder: the workers again, and each
// harness that a worker started itself. A finished run's folder is swept after
// some days, the ledger row stays.
func readDelegates(storeDir string) (map[string]bool, []Unreadable) {
	known := map[string]bool{}
	var bad []Unreadable
	ledger := delegationledger.NewStore(storeDir)
	runs, err := ledger.ReadAll()
	if err != nil {
		bad = append(bad, Unreadable{Path: ledger.Path(), Error: err.Error()})
	}
	for _, r := range runs {
		for _, session := range r.WorkerSessions {
			known[session] = true
		}
	}
	list := func(dir string) []os.DirEntry {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			bad = append(bad, Unreadable{Path: dir, Error: err.Error()})
		}
		return entries
	}
	folder := filepath.Join(storeDir, "delegate", "runs")
	for _, run := range list(folder) {
		if !run.IsDir() {
			continue
		}
		for _, f := range list(filepath.Join(folder, run.Name())) {
			name, events := strings.CutPrefix(f.Name(), "events-")
			if session, ok := strings.CutSuffix(name, ".ndjson"); ok && events {
				known[session] = true
			}
		}
	}
	return known, bad
}
