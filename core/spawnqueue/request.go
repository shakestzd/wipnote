// Package spawnqueue reads saved worker starts without launching workers.
package spawnqueue

import "time"

// Version is the request layout this binary reads and writes. A request of
// another version is kept exactly as it is and never started, changed or
// cancelled.
const Version = 1

// FileName is the queue's file in the project's delegate folder.
const FileName = "spawn-queue.ndjson"

// State is where a request stands.
type State string

const (
	// StateWaiting has no worker yet: there was no room, or the last start
	// failed and another one is due.
	StateWaiting State = "waiting"
	// StateStarted has its start line typed and waits for the worker's boot.
	StateStarted State = "started"
	// StateStopped is never started again. Reason says why.
	StateStopped State = "stopped"
)

// Spec is what the caller asked for, as plain values: the flags of delegate
// spawn and who asked. It holds no environment, no generated configuration
// and no pane, because the pane that asked may be gone when the start runs.
type Spec struct {
	Name          string   `json:"name,omitempty"`
	Harness       string   `json:"harness,omitempty"`
	WorkItem      string   `json:"work_item"`
	Brief         string   `json:"brief,omitempty"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
	Profile       string   `json:"profile,omitempty"`
	ProfileGiven  bool     `json:"profile_given,omitempty"`
	Tools         []string `json:"tools,omitempty"`
	MCP           []string `json:"mcp,omitempty"`
	Plugins       []string `json:"plugins,omitempty"`
	Extra         []string `json:"extra,omitempty"`
	UserRules     bool     `json:"user_rules,omitempty"`
	ProjectRules  bool     `json:"project_rules,omitempty"`
	CacheTTL      string   `json:"cache_ttl,omitempty"`
	Container     bool     `json:"container,omitempty"`
	Worktree      bool     `json:"worktree,omitempty"`
	Base          string   `json:"base,omitempty"` // with Worktree: the commit the base named when the start was queued
	Cwd           string   `json:"cwd,omitempty"`
	Branch        string   `json:"branch,omitempty"` // the branch Cwd was on when the start was queued
	CallerSession string   `json:"caller_session,omitempty"`
	CallerLabel   string   `json:"caller_label,omitempty"`
}

// Label names the request for a person: the worker's name, or its work item
// when the name is still to be derived.
func (s Spec) Label() string {
	if s.Name != "" {
		return s.Name
	}
	return s.WorkItem
}

// Request is one saved worker start. RunID is the run id of an attempt whose
// end is not known yet: it is saved here before the start and passed to the
// delegations ledger, which refuses a second row with the same id.
type Request struct {
	// SwitchID links records for people tracing a session switch.
	SwitchID string    `json:"switch_id,omitempty"`
	Version  int       `json:"version"`
	ID       string    `json:"id"`
	Spec     Spec      `json:"spec"`
	State    State     `json:"state"`
	RunID    string    `json:"run_id,omitempty"`
	Attempts int       `json:"attempts,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Enqueued time.Time `json:"enqueued"`
	Typed    time.Time `json:"typed,omitzero"`
}

// Entry is one line of the queue. An Unknown entry has a version this binary
// does not read: only its id and version are filled, and Raw is written back
// unchanged.
type Entry struct {
	Request
	Unknown bool
	Raw     []byte `json:"-"`
}
