package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/paths"
)

// sessionFamilyIndex is the JSON structure stored in
// .wipnote/session-families.json. It maps session_id -> session_family_id for
// all active/recent sessions in a project.
//
// This replaces the last-writer-wins .active-session for projects running
// parallel root sessions: each entry coexists without clobbering the others.
type sessionFamilyIndex struct {
	Families map[string]string `json:"families"` // session_id -> family_id
	// Order preserves registration history for older readers.
	Order []familyOrderEntry `json:"order,omitempty"`
}

// familyOrderEntry is one timestamped registration in the family index.
type familyOrderEntry struct {
	// SwitchID links records for people tracing a session switch.
	SwitchID  string `json:"switch_id,omitempty"`
	SessionID string `json:"session_id"`
	FamilyID  string `json:"family_id"`
	TS        int64  `json:"ts"` // unix nanoseconds at registration
}

// sessionFamilyMu serializes writes to session-families.json within a process.
// Cross-process safety is provided by an OS advisory file lock (flock) held
// across the whole read-modify-write — the atomic temp+rename only prevents
// torn files, not the lost-update race between concurrent launcher processes.
var sessionFamilyMu sync.Mutex

// familyIndexPath returns the path to the project's session family index file.
func familyIndexPath(projectDir string) string {
	return filepath.Join(projectDir, ".wipnote", "session-families.json")
}

// familyLockPath returns the path to the interprocess lock file guarding the
// session family index. It is a sibling of the index so it shares the same
// directory lifetime; it is never read for content, only flock()'d.
func familyLockPath(projectDir string) string {
	return filepath.Join(projectDir, ".wipnote", ".session-families.lock")
}

// withFamilyFileLock runs fn while holding an exclusive OS advisory lock on the
// project's family lock file, serializing the full read-modify-write across
// concurrent launcher processes. The in-process mutex is also held so goroutines
// in one process do not race on the same fd.
//
// Degradation: if the lock file cannot be created or locked (e.g. read-only or
// missing .wipnote dir, unusual filesystem), fn still runs under the in-process
// mutex only. This preserves single-process correctness and never hard-fails a
// launcher just because the lock dir is unavailable — the same best-effort
// contract the callers already rely on.
func withFamilyFileLock(projectDir string, fn func() error) error {
	sessionFamilyMu.Lock()
	defer sessionFamilyMu.Unlock()

	// Best-effort: ensure the .wipnote dir exists so the lock file can live
	// next to the index. Ignore errors — fn degrades to mutex-only below. A
	// repo with no store stays untouched: fn gets the mutex only.
	if !paths.StoreCreationAllowed(projectDir) {
		return fn()
	}
	_ = os.MkdirAll(filepath.Join(projectDir, ".wipnote"), 0o755)

	lf, err := os.OpenFile(familyLockPath(projectDir), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		// Lock dir unavailable — degrade to in-process serialization only.
		return fn()
	}
	defer lf.Close()

	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		// Could not acquire the OS lock — degrade rather than block forever.
		return fn()
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN) //nolint:errcheck

	return fn()
}

// RegisterSessionFamily records sessionID -> familyID in the project's family
// index. Multiple sessions may share the same familyID (resumed continuations).
// The write is atomic (temp+rename) so concurrent processes cannot corrupt it.
func RegisterSessionFamily(projectDir, sessionID, familyID string) error {
	return RegisterSessionFamilyForSwitch(projectDir, sessionID, familyID, "")
}

func RegisterSessionFamilyForSwitch(projectDir, sessionID, familyID, switchID string) error {
	if containerwrite.Active() {
		// A container worker never writes the shared index; the host folds
		// the entry in from the worker's own session file (slice 21).
		return containerwrite.SetFamily(filepath.Join(projectDir, ".wipnote"), sessionID, familyID)
	}
	return withFamilyFileLock(projectDir, func() error {
		idx, err := readFamilyIndexLocked(projectDir)
		if err != nil {
			return err
		}
		if idx.Families == nil {
			idx.Families = make(map[string]string)
		}
		idx.Families[sessionID] = familyID
		// Append a timestamped order entry. Drop any prior entry for the same
		// session so "most recent" reflects the latest registration and the
		// slice does not grow unbounded across re-registrations.
		filtered := idx.Order[:0]
		for _, e := range idx.Order {
			if e.SessionID != sessionID {
				filtered = append(filtered, e)
			}
		}
		idx.Order = append(filtered, familyOrderEntry{
			SwitchID: switchID, SessionID: sessionID,
			FamilyID: familyID,
			TS:       time.Now().UnixNano(),
		})
		return writeFamilyIndexLocked(projectDir, idx)
	})
}

// SessionFamilyFor returns the family ID registered for an exact session ID,
// or "" when that session has no recorded family. This is the precise lookup
// used when the launcher knows the concrete resumed session ID — it avoids
// inheriting an arbitrary family from an unrelated parallel root.
func SessionFamilyFor(projectDir, sessionID string) string {
	family, _ := LookupSessionFamily(projectDir, sessionID)
	return family
}

// LookupSessionFamily distinguishes an unregistered session from a broken record.
func LookupSessionFamily(projectDir, sessionID string) (string, error) {
	if projectDir == "" || sessionID == "" {
		return "", nil
	}
	st, stateErr := ReadSessionState(projectDir, sessionID)
	if st != nil && st.SessionFamilyID != "" {
		return st.SessionFamilyID, nil
	}
	families, err := ReadSessionFamilyIndex(projectDir)
	if families[sessionID] == "" && stateErr != nil {
		return "", stateErr
	}
	return families[sessionID], err
}

// ReadSessionFamilyIndex reads the project's family index. Returns an empty
// index (not an error) when the file does not exist.
func ReadSessionFamilyIndex(projectDir string) (map[string]string, error) {
	idx, err := readFamilyIndexLocked(projectDir)
	if idx.Families == nil {
		idx.Families = map[string]string{}
	}
	return idx.Families, err
}

func readFamilyIndexLocked(projectDir string) (sessionFamilyIndex, error) {
	var idx sessionFamilyIndex
	b, err := os.ReadFile(familyIndexPath(projectDir))
	if os.IsNotExist(err) {
		return idx, nil
	}
	if err != nil {
		return idx, err
	}
	err = json.Unmarshal(b, &idx)
	return idx, err
}

// writeFamilyIndexLocked atomically writes the family index.
func writeFamilyIndexLocked(projectDir string, idx sessionFamilyIndex) error {
	b, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	dir := filepath.Join(projectDir, ".wipnote")
	tmp, err := os.CreateTemp(dir, ".session-families.tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o644)
	return os.Rename(tmpPath, familyIndexPath(projectDir))
}

// SessionStateFile is the per-session state stored in
// .wipnote/sessions/<session_id>/state.json. It contains the harness-neutral
// session identity and family linkage, allowing each session to have its own
// fallback without the last-writer-wins collisions of .active-session.
type SessionStateFile struct {
	// SwitchID links records for people tracing a session switch.
	SwitchID        string `json:"switch_id,omitempty"`
	SessionID       string `json:"session_id"`
	AgentID         string `json:"agent_id"`
	SessionFamilyID string `json:"session_family_id"`
	Timestamp       int64  `json:"timestamp"`
}

// sessionStatePath returns the per-session state file path.
func sessionStatePath(projectDir, sessionID string) string {
	return filepath.Join(projectDir, ".wipnote", "sessions", sessionID, "state.json")
}

// WriteSessionState writes per-session state to the session-scoped directory.
// Unlike .active-session, each session has its own file so parallel sessions
// cannot overwrite each other.
func WriteSessionState(projectDir, sessionID, agentID, familyID string) error {
	return WriteSessionStateForSwitch(projectDir, sessionID, agentID, familyID, "")
}

func WriteSessionStateForSwitch(projectDir, sessionID, agentID, familyID, switchID string) error {
	if projectDir == "" || sessionID == "" {
		return nil
	}
	sessDir := filepath.Join(projectDir, ".wipnote", "sessions", sessionID)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		return err
	}
	state := SessionStateFile{
		SwitchID: switchID, SessionID: sessionID,
		AgentID:         agentID,
		SessionFamilyID: familyID,
		Timestamp:       time.Now().Unix(),
	}
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	path := sessionStatePath(projectDir, sessionID)
	tmp, err := os.CreateTemp(sessDir, ".state.tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o644)
	return os.Rename(tmpPath, path)
}

// ReadSessionState reads the per-session state for the given session. Returns
// (nil, nil) when the file does not exist (session predates per-session state).
func ReadSessionState(projectDir, sessionID string) (*SessionStateFile, error) {
	path := sessionStatePath(projectDir, sessionID)
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var state SessionStateFile
	if err := json.Unmarshal(b, &state); err != nil {
		return nil, err
	}
	return &state, nil
}
