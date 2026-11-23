package workitem

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/oplog"
)

// syncCollections maps the item types that sync to their store folder. Their
// HTML is rendered from the node alone, so a replayed log can rebuild it. Plans
// and specs carry a page body the log does not hold, and a track can be a
// folder, so those stay out (feat-b6f45fb1).
var syncCollections = map[string]string{"feature": "features", "bug": "bugs", "spike": "spikes"}

// syncIDPrefixes are the id prefixes of the types in syncCollections.
var syncIDPrefixes = []string{"feat-", "bug-", "spk-"}

// SyncReport is the result of syncing a store's operation log with a folder.
type SyncReport struct {
	Received int      // change files taken in
	Sent     int      // change files copied out
	Updated  []string // ids whose HTML was written from the merged log
	Removed  []string // ids whose HTML was removed by a received delete
	Rejected []string // incoming files refused, as "item/file: reason"
	Skipped  int      // items in the folder of a type that does not sync
}

// SyncOpLog merges the store's operation log with exchangeDir, a plain folder
// holding one sub-folder of change files per item. For each feature, bug and
// spike it catches the local log up with the local HTML, takes in the change
// files the store lacks, writes the item's HTML from the merged log when
// anything came in, and copies out the change files the folder lacks.
func SyncOpLog(storeDir, exchangeDir string) (SyncReport, error) {
	var r SyncReport
	if err := checkExchangeDir(exchangeDir); err != nil {
		return r, err
	}
	ids, skipped, err := syncItemIDs(storeDir, exchangeDir)
	if err != nil {
		return r, err
	}
	r.Skipped = skipped
	for _, id := range ids {
		if err := syncOne(storeDir, exchangeDir, id, &r); err != nil {
			return r, fmt.Errorf("%s: %w", id, err)
		}
	}
	rels, skippedFiles, err := syncFileRels(storeDir, exchangeDir)
	if err != nil {
		return r, err
	}
	r.Skipped += skippedFiles
	for _, rel := range rels {
		if err := syncFile(storeDir, exchangeDir, rel, &r); err != nil {
			return r, fmt.Errorf("%s: %w", rel, err)
		}
	}
	return r, nil
}

// checkExchangeDir refuses a folder that is a store's own ops folder. Files
// copied straight into another store would never reach its HTML, and its next
// write would undo them.
func checkExchangeDir(exchangeDir string) error {
	abs, err := filepath.Abs(exchangeDir)
	if err != nil {
		return err
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if filepath.Base(dir) == ".wipnote" {
			return fmt.Errorf("%s is inside a wipnote store; sync with a plain folder that each copy of the store syncs with", exchangeDir)
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return os.MkdirAll(abs, 0o755)
}

// syncItemIDs lists the items to sync: every local feature, bug and spike, and
// every item of those types with changes in the store or the folder.
func syncItemIDs(storeDir, exchangeDir string) (ids []string, skipped int, err error) {
	seen := map[string]bool{}
	add := func(id string, countSkip bool) {
		if seen[id] {
			return
		}
		seen[id] = true
		if strings.HasPrefix(id, fileIDPrefix) {
			return // a file record: syncFileRels handles it
		}
		for _, p := range syncIDPrefixes {
			if strings.HasPrefix(id, p) {
				ids = append(ids, id)
				return
			}
		}
		if countSkip {
			skipped++
		}
	}
	for _, coll := range syncCollections {
		files, gerr := filepath.Glob(filepath.Join(storeDir, coll, "*.html"))
		if gerr != nil {
			return nil, 0, gerr
		}
		for _, f := range files {
			add(strings.TrimSuffix(filepath.Base(f), ".html"), false)
		}
	}
	for i, dir := range []string{oplog.OpsDir(storeDir), exchangeDir} {
		found, lerr := oplog.ItemIDs(dir)
		if lerr != nil {
			return nil, 0, lerr
		}
		for _, id := range found {
			add(id, i == 1)
		}
	}
	sort.Strings(ids)
	return ids, skipped, nil
}

func syncOne(storeDir, exchangeDir, id string, r *SyncReport) error {
	path := NodePath(storeDir, id)
	lockPath := path
	if lockPath == "" {
		lockPath = oplog.Dir(storeDir, id)
		if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
			return err
		}
	}
	defer LockFeatureForWrite(lockPath)()

	// The local HTML is the truth for local work: log it before merging.
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		state, err := nodeState(string(data))
		if err != nil {
			return err
		}
		if _, err := oplog.Record(storeDir, id, state); err != nil {
			return err
		}
	}
	local, remote := oplog.Dir(storeDir, id), filepath.Join(exchangeDir, id)
	got, rejected, err := oplog.CopyChanges(remote, local, id, time.Now())
	r.Rejected = append(r.Rejected, rejected...)
	if err != nil {
		return err
	}
	r.Received += got
	if got > 0 {
		if err := renderFromLog(storeDir, id, path, r); err != nil {
			return err
		}
	}
	sent, _, err := oplog.CopyChanges(local, remote, id, time.Now())
	r.Sent += sent
	return err
}

// renderFromLog writes the item's HTML from its replayed log, or removes it
// when the log ends in a delete. path is the item's current HTML, or "".
func renderFromLog(storeDir, id, path string, r *SyncReport) error {
	changes, err := oplog.Load(storeDir, id)
	if err != nil {
		return err
	}
	state := oplog.Replay(changes)
	if state == nil {
		if path != "" {
			if err := os.Remove(path); err != nil {
				return err
			}
			r.Removed = append(r.Removed, id)
		}
		return nil
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	var node models.Node
	if err := json.Unmarshal(data, &node); err != nil {
		return fmt.Errorf("the merged log is not a work item: %w", err)
	}
	coll, ok := syncCollections[node.Type]
	if !ok || node.ID != id {
		return fmt.Errorf("the merged log holds type %q and id %q", node.Type, node.ID)
	}
	dir := filepath.Join(storeDir, coll)
	if path != "" {
		dir = filepath.Dir(path)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeNodeFromState(dir, &node, state); err != nil {
		return err
	}
	r.Updated = append(r.Updated, id)
	return nil
}
