package workitem

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/oplog"
)

// opLogOffEnv turns the operation log off when set to "off". The HTML is the
// source of truth, so nothing is lost: `wipnote ops verify --repair` catches the
// log up later.
const opLogOffEnv = "WIPNOTE_OPLOG"

// recordNodeOps appends to the item's operation log the change that produced
// html, the HTML just written to dir. The state comes from parsing that HTML,
// not from the node in memory, so the log replays to exactly what the file
// holds. A failure is reported and never fails the write (feat-981d04d9).
func recordNodeOps(dir, id, html string) {
	if os.Getenv(opLogOffEnv) == "off" {
		return
	}
	node, err := htmlparse.ParseString(html)
	if err == nil {
		var state map[string]any
		if state, err = oplog.State(node); err == nil {
			_, err = oplog.Record(filepath.Dir(dir), id, state)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "wipnote: operation log for %s not updated: %v\n", id, err)
	}
}

// recordNodeDelete appends a delete to the item's operation log.
func recordNodeDelete(dir, id string) {
	if os.Getenv(opLogOffEnv) == "off" {
		return
	}
	if _, err := oplog.Record(filepath.Dir(dir), id, nil); err != nil {
		fmt.Fprintf(os.Stderr, "wipnote: operation log for %s not updated: %v\n", id, err)
	}
}

// opLogCollections are the store folders whose records go through WriteNodeHTML.
var opLogCollections = []string{"features", "bugs", "spikes", "tracks", "plans", "specs"}

// OpLogReport is the result of checking a store's operation logs.
type OpLogReport struct {
	Checked  int      // records read
	Matching int      // records whose log replays to their HTML
	Behind   []string // ids whose log did not replay to their HTML
	Repaired int      // of Behind, logs caught up by this run
	Unread   []string // files that could not be parsed, as "path: reason"
}

// VerifyOpLog replays each record's operation log and compares the result with
// the record's HTML. With repair it appends, to each log that is behind, the
// change that catches it up: for a record with no log that is one change holding
// its whole state.
func VerifyOpLog(storeDir string, repair bool) (OpLogReport, error) {
	var r OpLogReport
	for _, coll := range opLogCollections {
		files, err := filepath.Glob(filepath.Join(storeDir, coll, "*.html"))
		if err != nil {
			return r, err
		}
		for _, path := range files {
			id, err := verifyOne(storeDir, path, repair, &r)
			if err != nil {
				r.Unread = append(r.Unread, fmt.Sprintf("%s: %v", path, err))
			} else if id != "" {
				r.Behind = append(r.Behind, id)
			}
		}
	}
	return r, nil
}

// verifyOne checks one record and returns its id when its log was behind.
func verifyOne(storeDir, path string, repair bool, r *OpLogReport) (string, error) {
	defer LockFeatureForWrite(path)()
	node, err := htmlparse.ParseFile(path)
	if err != nil {
		return "", err
	}
	state, err := oplog.State(node)
	if err != nil {
		return "", err
	}
	id := filepath.Base(path)
	id = id[:len(id)-len(".html")]
	r.Checked++
	ok, err := oplog.Check(storeDir, id, state)
	if err != nil {
		return "", err
	}
	if ok {
		r.Matching++
		return "", nil
	}
	if repair {
		if _, err := oplog.Record(storeDir, id, state); err != nil {
			return "", err
		}
		r.Repaired++
	}
	return id, nil
}
