// Package spawnqueue is the outbox of worker starts that had no room: a
// start the load guard or the worker limit refused is saved here and started
// later, exactly once, by whichever wipnote process drains the queue next.
//
// It follows internal/commitqueue: one NDJSON line per request, an attempt
// counter, and a request that stops with its reason after MaxAttempts. Nothing
// runs in the background. A waiting start pauses while no wipnote process runs.
//
// The queue stores and claims requests and knows nothing about workers. A
// Starter starts them (internal/delegate/session), and Drain joins the two.
// The whole of a drain runs under one strict file lock, which the kernel
// releases when its process dies, so no process id is ever read as proof that
// an owner lives.
package spawnqueue

import (
	queue "github.com/shakestzd/wipnote/core/spawnqueue"
	"time"
)

// MaxAttempts is how many failed starts a request gets before it stops with
// its reason. A refusal for load or slots is waiting and not a failed start.
const MaxAttempts = 3

// BootGrace is how long a typed start line may take to run before the start
// counts as failed. The line runs as soon as the pane's shell reads it.
const BootGrace = 2 * time.Minute

// MaxRequestBytes is the largest request, as its saved line, that Add takes.
// A larger one is refused there, so the queue never holds a line that is a
// burden to read on every drain.
const MaxRequestBytes = 1 << 20

// DrainTick is how often a delegate wait or watch drains the queue while it
// runs. With nothing queued a tick reads one file size.
const DrainTick = 20 * time.Second

// The store and the hooks share the on-disk format and reader.
type State = queue.State
type Spec = queue.Spec
type Request = queue.Request
type Entry = queue.Entry

const (
	Version      = queue.Version
	FileName     = queue.FileName
	StateWaiting = queue.StateWaiting
	StateStarted = queue.StateStarted
	StateStopped = queue.StateStopped
)
