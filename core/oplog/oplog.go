// Package oplog keeps an append-only operation log beside a store's records.
//
// Each write of a record appends one immutable change file under
// <store>/ops/<record id>/. A change holds the operations that turn the state
// the log already replays to into the state just written. File names sort in
// replay order, and no file is ever edited, so two copies of a store merge by
// copying each other's files (feat-981d04d9).
//
// The record's HTML stays the source of truth: the log is derived from it and
// Check proves the two agree.
package oplog

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// Operation kinds.
const (
	KindSet      = "set"       // set a field, or one key of a map field
	KindUnset    = "unset"     // remove a field, or one key of a map field
	KindEdgeAdd  = "edge_add"  // add or replace the edge (Field, Key)
	KindEdgeDel  = "edge_del"  // remove the edge (Field, Key)
	KindEdgesSet = "edges_set" // replace one relationship's whole edge list
	KindDelete   = "delete"    // the record was deleted
)

const (
	dirName     = "ops"
	replicaFile = ".replica"
	edgesField  = "edges"
	edgeKey     = "target_id"
	changeExt   = ".json"
)

// keyedFields are map fields whose keys change independently, so two writers
// that set different keys both win.
var keyedFields = map[string]bool{"properties": true, "rows": true, "sections": true}

// Op is one operation. Key is empty for a whole-field operation. For an edge
// operation Field is the relationship and Key the target id.
type Op struct {
	Kind  string          `json:"op"`
	Field string          `json:"field,omitempty"`
	Key   string          `json:"key,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// Change is one write: the operations, when they happened and which copy of the
// store made them.
type Change struct {
	Item    string `json:"item"`
	Clock   string `json:"clock"`
	Replica string `json:"replica"`
	Ops     []Op   `json:"ops"`

	name string // file name, which fixes the replay order
}

// Dir is the folder holding one record's changes.
func Dir(storeDir, itemID string) string { return filepath.Join(storeDir, dirName, itemID) }

// Load reads a record's changes in replay order. A record with no log returns
// none.
func Load(storeDir, itemID string) ([]Change, error) {
	dir := Dir(storeDir, itemID)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var changes []Change
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), changeExt) || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var c Change
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(dir, e.Name()), err)
		}
		c.name = e.Name()
		changes = append(changes, c)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].name < changes[j].name })
	return changes, nil
}

// Replay folds changes into a record's state. It returns nil for a record that
// has no changes or was deleted. A delete wins over every other change, whatever
// its clock: an edit made on one copy while another deleted the record would
// otherwise bring back a record holding only the edited fields.
func Replay(changes []Change) map[string]any {
	var state map[string]any
	for _, c := range changes {
		for _, op := range c.Ops {
			if op.Kind == KindDelete {
				return nil
			}
		}
		state = Apply(state, c.Ops)
	}
	return state
}

// Apply returns state with ops applied. It does not change state.
func Apply(state map[string]any, ops []Op) map[string]any {
	out := clone(state)
	for _, op := range ops {
		if op.Kind == KindDelete {
			out = nil
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		applyOne(out, op)
	}
	return out
}

func applyOne(state map[string]any, op Op) {
	switch op.Kind {
	case KindSet:
		v := decode(op.Value)
		if op.Key == "" {
			state[op.Field] = v
			return
		}
		m, _ := state[op.Field].(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		m[op.Key] = v
		state[op.Field] = m
	case KindUnset:
		if op.Key == "" {
			delete(state, op.Field)
			return
		}
		if m, _ := state[op.Field].(map[string]any); m != nil {
			delete(m, op.Key)
			if len(m) == 0 {
				delete(state, op.Field)
			}
		}
	case KindEdgeAdd, KindEdgeDel, KindEdgesSet:
		applyEdge(state, op)
	}
}

func applyEdge(state map[string]any, op Op) {
	edges, _ := state[edgesField].(map[string]any)
	if edges == nil {
		edges = map[string]any{}
	}
	list, _ := edges[op.Field].([]any)
	switch op.Kind {
	case KindEdgesSet:
		list, _ = decode(op.Value).([]any)
	case KindEdgeAdd:
		v := decode(op.Value)
		if i := edgeIndex(list, op.Key); i >= 0 {
			list[i] = v
		} else {
			list = append(list, v)
		}
	case KindEdgeDel:
		if i := edgeIndex(list, op.Key); i >= 0 {
			list = append(list[:i:i], list[i+1:]...)
		}
	}
	if len(list) == 0 {
		delete(edges, op.Field)
	} else {
		edges[op.Field] = list
	}
	if len(edges) == 0 {
		delete(state, edgesField)
	} else {
		state[edgesField] = edges
	}
}

func edgeIndex(list []any, target string) int {
	for i, e := range list {
		if edgeTarget(e) == target {
			return i
		}
	}
	return -1
}

func edgeTarget(e any) string {
	m, _ := e.(map[string]any)
	t, _ := m[edgeKey].(string)
	return t
}

// Record appends the change that turns the record's replayed log into state,
// and returns how many operations it wrote. A nil state records a delete. It
// writes nothing when the log already replays to state.
func Record(storeDir, itemID string, state map[string]any) (int, error) {
	return RecordAt(storeDir, itemID, state, time.Now())
}

// RecordAt is Record with the time the state was written, for a record whose
// file was changed before this call: its modification time orders the change.
func RecordAt(storeDir, itemID string, state map[string]any, at time.Time) (int, error) {
	changes, err := Load(storeDir, itemID)
	if err != nil {
		return 0, err
	}
	ops := Diff(Replay(changes), state)
	if len(ops) == 0 {
		return 0, nil
	}
	last := ""
	if n := len(changes); n > 0 {
		last = changes[n-1].Clock
	}
	return len(ops), appendChange(storeDir, itemID, last, ops, at)
}

// Check reports whether the record's log replays to state.
func Check(storeDir, itemID string, state map[string]any) (bool, error) {
	changes, err := Load(storeDir, itemID)
	if err != nil {
		return false, err
	}
	return len(Diff(Replay(changes), state)) == 0, nil
}

// State turns a record into the form the log works on: its JSON, decoded.
func State(record any) (map[string]any, error) {
	data, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func appendChange(storeDir, itemID, lastClock string, ops []Op, at time.Time) error {
	dir := Dir(storeDir, itemID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	c := Change{Item: itemID, Clock: nextClock(lastClock, at), Replica: replicaID(storeDir), Ops: ops}
	data, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	name := c.Clock + "-" + c.Replica + "-" + hex.EncodeToString(sum[:6]) + changeExt
	return filelock.WriteFileAtomic(filepath.Join(dir, name), append(data, '\n'), 0o644)
}

// nextClock returns a hybrid logical clock value after last: wall-clock
// milliseconds and a counter, as fixed-width text that sorts in time order. A
// wall clock that has not passed last advances the counter instead, so a change
// always orders after the ones it was built on.
func nextClock(last string, now time.Time) string {
	wall, counter := now.UTC().UnixMilli(), 0
	var lastWall int64
	var lastCounter int
	if _, err := fmt.Sscanf(last, "%d-%x", &lastWall, &lastCounter); err == nil && wall <= lastWall {
		wall, counter = lastWall, lastCounter+1
	}
	return fmt.Sprintf("%013d-%04x", wall, counter)
}

// replicaID names this copy of the store. It lives in the store's ops folder
// and a transport must never copy it, or two copies would share a name.
func replicaID(storeDir string) string {
	path := filepath.Join(storeDir, dirName, replicaFile)
	if data, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(data)); id != "" {
			return id
		}
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b) // crypto/rand does not fail on supported platforms
	id := hex.EncodeToString(b)
	if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
		_, _ = f.WriteString(id + "\n")
		_ = f.Close()
		return id
	}
	// Lost a race to another writer: use the id it wrote.
	if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) != "" {
		return strings.TrimSpace(string(data))
	}
	return id
}

func decode(raw json.RawMessage) any {
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

func encode(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}

func clone(state map[string]any) map[string]any {
	if state == nil {
		return nil
	}
	out, _ := decode(encode(state)).(map[string]any)
	return out
}
