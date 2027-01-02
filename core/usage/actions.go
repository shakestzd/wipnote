package usage

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Action kinds recorded in the actions ledger, one per lever.
const (
	ActionClip       = "clip"          // `wipnote clip` trimmed a command's output
	ActionClipPass   = "clip_pass"     // `wipnote clip` ran but the output was small
	ActionReadLimit  = "read_limit"    // a large Read got a line limit
	ActionMCPClip    = "mcp_clip"      // an MCP/browser result was trimmed
	ActionMCPAdvice  = "mcp_advice"    // an MCP result was too big and could not be trimmed
	ActionHandoff    = "handoff"       // a handoff brief was written
	ActionColdResume = "cold_resume"   // the cold-resume cost was shown
	ActionColdBlock  = "cold_block"    // the first prompt to a cold session was held
	ActionDelegate   = "delegate_hint" // the delegation hint was injected
)

// Action is one thing wipnote did to keep context small, so the user can see
// what it did and why (`wipnote usage --actions`).
type Action struct {
	Time       time.Time `json:"ts"`
	Session    string    `json:"session,omitempty"`
	Kind       string    `json:"kind"`
	Subject    string    `json:"subject,omitempty"` // command prefix, tool or file
	SavedChars int64     `json:"saved_chars,omitempty"`
	Path       string    `json:"path,omitempty"` // where the full content was kept
}

// ActionsPath is the store's actions ledger (gitignored as runtime telemetry).
func ActionsPath(storeDir string) string { return filepath.Join(storeDir, "usage", "actions.jsonl") }

// RecordAction appends a to the ledger. It is best effort: a lever never
// fails because its record could not be written.
func RecordAction(storeDir string, a Action) {
	if storeDir == "" {
		return
	}
	if a.Time.IsZero() {
		a.Time = time.Now().UTC()
	}
	_ = appendRecord(ActionsPath(storeDir), a)
}

// ReadActions returns the ledger's actions at or after since.
func ReadActions(storeDir string, since time.Time) []Action {
	f, err := os.Open(ActionsPath(storeDir))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Action
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var a Action
		if json.Unmarshal(sc.Bytes(), &a) == nil && !a.Time.Before(since) {
			out = append(out, a)
		}
	}
	return out
}
