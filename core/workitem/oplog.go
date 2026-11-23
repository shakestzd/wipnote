package workitem

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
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
	if os.Getenv(opLogOffEnv) == "off" || !keepsOpLog(dir) {
		return
	}
	state, err := nodeState(html)
	if err == nil {
		_, err = oplog.Record(filepath.Dir(dir), id, state)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "wipnote: operation log for %s not updated: %v\n", id, err)
	}
}

// recordNodeDelete appends a delete to the item's operation log.
func recordNodeDelete(dir, id string) {
	if os.Getenv(opLogOffEnv) == "off" || !keepsOpLog(dir) {
		return
	}
	if _, err := oplog.Record(filepath.Dir(dir), id, nil); err != nil {
		fmt.Fprintf(os.Stderr, "wipnote: operation log for %s not updated: %v\n", id, err)
	}
}

// opLogCollections are the store folders whose items keep a field-level log.
// Plans and tracks sync as whole files instead (see oplog_sync_files.go), so a
// field-level log for them would never be read.
var opLogCollections = []string{"features", "bugs", "spikes"}

func keepsOpLog(dir string) bool {
	for _, c := range opLogCollections {
		if filepath.Base(dir) == c {
			return true
		}
	}
	return false
}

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
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	state, err := nodeState(string(data))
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

// sectionsField holds, in an item's logged state, the supplemental sections of
// its HTML by class. They are not part of the node, so without this a copy of
// the store built from the log would lose them.
const sectionsField = "sections"

// nodeState is the state an item's log holds for html: the parsed node, plus
// its supplemental sections.
func nodeState(html string) (map[string]any, error) {
	node, err := htmlparse.ParseString(html)
	if err != nil {
		return nil, err
	}
	state, err := oplog.State(node)
	if err != nil {
		return nil, err
	}
	sections := map[string]any{}
	for _, class := range supplementalClasses {
		if s, ok := extractSection(html, class); ok {
			sections[class] = s
		}
	}
	if len(sections) > 0 {
		state[sectionsField] = sections
	}
	return state, nil
}

// writeNodeFromState writes an item's HTML from a merged log state: the node,
// with the state's supplemental sections in place of the file's own.
func writeNodeFromState(dir string, node *models.Node, state map[string]any) error {
	html, err := renderNodeHTML(node)
	if err != nil {
		return fmt.Errorf("render %s: %w", node.ID, err)
	}
	var sections []string
	merged, _ := state[sectionsField].(map[string]any)
	for _, class := range supplementalClasses {
		if s, ok := merged[class].(string); ok && strings.HasPrefix(s, `<section class="`+class+`"`) {
			sections = append(sections, s)
		}
	}
	if len(sections) > 0 {
		html = insertSections(html, sections)
	}
	path := filepath.Join(dir, node.ID+".html")
	if err := filelock.WriteFileAtomic(path, []byte(html), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	recordNodeOps(dir, node.ID, html)
	return nil
}
