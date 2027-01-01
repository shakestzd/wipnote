package spawnqueue

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// Refusals. Test them with errors.Is.
var (
	ErrQueued    = errors.New("spawn queue: a start for this worker already waits")
	ErrNoRequest = errors.New("spawn queue: no such request")
	ErrUnknown   = errors.New("spawn queue: the request has a version this wipnote does not read; it was left as it is")
	ErrTooLarge  = fmt.Errorf("spawn queue: the request is larger than %d bytes; shorten the brief or start without --queue", MaxRequestBytes)
)

// Queue is the queue of one project, in dir.
type Queue struct {
	dir string
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// New returns the queue kept in dir, the project's delegate folder.
func New(dir string) *Queue { return &Queue{dir: dir} }

// Dir is the folder that holds the queue.
func (q *Queue) Dir() string { return q.dir }

// Path is the queue's file.
func (q *Queue) Path() string { return filepath.Join(q.dir, FileName) }

func (q *Queue) now() time.Time {
	if q.Now != nil {
		return q.Now().UTC()
	}
	return time.Now().UTC()
}

// Pending reports whether anything is queued. It takes no lock and reads one
// file size, so a verb can ask on every run.
func (q *Queue) Pending() bool {
	fi, err := os.Stat(q.Path())
	return err == nil && fi.Size() > 0
}

// List reads the queue in order. It takes no lock: the file is only ever
// replaced whole.
func (q *Queue) List() ([]Entry, error) {
	data, err := os.ReadFile(q.Path())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("spawn queue: %w", err)
	}
	var entries []Entry
	for line := range bytes.SplitSeq(data, []byte("\n")) { // no line is too long to read
		if line = bytes.TrimSpace(line); len(line) > 0 {
			entries = append(entries, parseEntry(line))
		}
	}
	return entries, nil
}

// parseEntry reads one line. A line of another version, or one that does not
// parse, is kept as it is.
func parseEntry(line []byte) Entry {
	e := Entry{raw: append([]byte(nil), line...)}
	var head struct {
		Version int    `json:"version"`
		ID      string `json:"id"`
	}
	_ = json.Unmarshal(line, &head)
	if head.Version != Version || json.Unmarshal(line, &e.Request) != nil {
		e.Request, e.Unknown = Request{Version: head.Version, ID: head.ID}, true
	}
	return e
}

// errBusy: another process holds the queue lock.
var errBusy = errors.New("spawn queue: another process holds the lock")

// locked runs fn over the requests under the queue's strict lock; save writes
// them back. A lock that cannot be taken does nothing and is an error. With
// wait false a lock that another process holds is errBusy instead of a wait.
func (q *Queue) locked(wait bool, fn func(entries *[]Entry, save func() error) error) error {
	if err := os.MkdirAll(q.dir, 0o700); err != nil {
		return fmt.Errorf("spawn queue: %w", err)
	}
	release, err := q.lock(wait)
	if err != nil {
		return err
	}
	defer release()
	entries, err := q.List()
	if err != nil {
		return err
	}
	return fn(&entries, func() error { return q.write(entries) })
}

func (q *Queue) lock(wait bool) (func(), error) {
	release, held, err := filelock.TryGuardStrict(q.Path())
	if err == nil && !held {
		if !wait {
			return nil, errBusy
		}
		release, err = filelock.GuardStrict(q.Path())
	}
	if err != nil {
		return nil, fmt.Errorf("spawn queue: nothing was done: %w", err)
	}
	return release, nil
}

// Find resolves a worker name, as it is displayed, to its request: the
// active one before a stopped one. It takes no lock.
func (q *Queue) Find(name string) (Request, bool, error) {
	return q.read(func(entries []Entry) int { return resolve(entries, name, false) })
}

// Get returns the request with that id. It takes no lock.
func (q *Queue) Get(id string) (Request, bool, error) {
	return q.read(func(entries []Entry) int { return byID(entries, id) })
}

func (q *Queue) read(pick func([]Entry) int) (Request, bool, error) {
	if !q.Pending() {
		return Request{}, false, nil
	}
	entries, err := q.List()
	if i := pick(entries); err == nil && i >= 0 {
		return entries[i].Request, true, nil
	}
	return Request{}, false, err
}

// write replaces the file with entries. The mode is the run folder's: the
// brief of a request is the caller's text.
func (q *Queue) write(entries []Entry) error {
	var buf bytes.Buffer
	for _, e := range entries {
		line := e.raw
		if !e.Unknown {
			var err error
			if line, err = json.Marshal(e.Request); err != nil {
				return fmt.Errorf("spawn queue: %w", err)
			}
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return filelock.WriteFileAtomic(q.Path(), buf.Bytes(), 0o600)
}

// Add saves a new waiting request. One worker has at most one request that
// is not stopped. A request larger than MaxRequestBytes is refused.
func (q *Queue) Add(spec Spec) (Request, error) {
	r := Request{Version: Version, ID: newID(), Spec: spec, State: StateWaiting, Enqueued: q.now()}
	if line, err := json.Marshal(r); err != nil || len(line) > MaxRequestBytes {
		return Request{}, firstErr(err, ErrTooLarge)
	}
	err := q.locked(true, func(entries *[]Entry, save func() error) error {
		if i := resolve(*entries, spec.Label(), false); i >= 0 && (*entries)[i].State != StateStopped {
			return fmt.Errorf("%w: %s is request %s", ErrQueued, spec.Label(), (*entries)[i].ID)
		}
		*entries = append(*entries, Entry{Request: r})
		return save()
	})
	return r, err
}

// newID returns qs- plus 8 random hex.
func newID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("spawnqueue: crypto/rand: %v", err))
	}
	return "qs-" + hex.EncodeToString(b[:])
}

// byID is the index of the request with that id, or -1.
func byID(entries []Entry, id string) int {
	for i, e := range entries {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// resolve is the one rule that turns what a person typed into a request: an
// exact id first (with ids), then the active request of that name as it is
// displayed, then a stopped one. It returns the index, or -1.
func resolve(entries []Entry, key string, ids bool) int {
	if i := byID(entries, key); ids && i >= 0 {
		return i
	}
	stopped := -1
	for i, e := range entries {
		switch {
		case e.Unknown || e.Spec.Label() != key:
		case e.State != StateStopped:
			return i
		case stopped < 0:
			stopped = i
		}
	}
	return stopped
}
