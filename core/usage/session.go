package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SessionUsage is a session's running total, kept in the store so the status
// line, `wipnote usage --item` and lineage can attribute what a session cost.
// It is rebuilt incrementally: each update reads only the transcript bytes
// written since the last one.
type SessionUsage struct {
	SessionID  string             `json:"session_id"`
	Transcript string             `json:"transcript"`
	Offset     int64              `json:"offset"`
	Units      float64            `json:"units"`
	Calls      int                `json:"calls"`
	PeakCtx    int64              `json:"peak_context"`
	ByItem     map[string]float64 `json:"by_item,omitempty"`
	RecentIDs  []string           `json:"recent_ids,omitempty"`
	CatchingUp bool               `json:"catching_up,omitempty"` // older bytes not counted yet
	Updated    time.Time          `json:"updated"`
}

// SessionsDir is where per-session usage lives inside a store. The .jsonl
// suffix keeps it under the managed .gitignore's runtime-telemetry rule.
func SessionsDir(storeDir string) string { return filepath.Join(storeDir, "usage", "sessions") }

func sessionPath(storeDir, sessionID string) (string, error) {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) || sessionID == "." || sessionID == ".." {
		return "", errors.New("unusable session id")
	}
	return filepath.Join(SessionsDir(storeDir), sessionID+".jsonl"), nil
}

// LoadSession reads a session's usage, or a fresh record when there is none.
func LoadSession(storeDir, sessionID string) SessionUsage {
	s := SessionUsage{SessionID: sessionID}
	p, err := sessionPath(storeDir, sessionID)
	if err != nil {
		return s
	}
	if data, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// LoadAllSessions reads every session usage record in the store.
func LoadAllSessions(storeDir string) []SessionUsage {
	entries, _ := os.ReadDir(SessionsDir(storeDir))
	var out []SessionUsage
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || e.IsDir() {
			continue
		}
		out = append(out, LoadSession(storeDir, id))
	}
	return out
}

// Save writes the record atomically.
func (s *SessionUsage) Save(storeDir string) error {
	p, err := sessionPath(storeDir, s.SessionID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	// A temp file of its own, so two overlapping statusline runs never
	// rename each other's half-written copy.
	f, err := os.CreateTemp(filepath.Dir(p), filepath.Base(p)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.Write(append(data, '\n'))
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(f.Name())
		return errors.Join(werr, cerr)
	}
	if err := os.Rename(f.Name(), p); err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return nil
}

// Advance counts the main-chain calls written to transcript since the last
// update and attributes their units to item (the work item active now; ""
// for none). It reads at most maxBytes or for at most deadline; what it does
// not reach is counted on a later update.
func (s *SessionUsage) Advance(transcript, item string, maxBytes int64, deadline time.Duration) error {
	if transcript != s.Transcript {
		s.Transcript, s.Offset = transcript, 0 // a new file (e.g. after /clear): start over
	}
	f, err := os.Open(transcript)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() < s.Offset {
		s.Offset = 0 // the file was truncated or replaced at the same path: start over
	}
	if _, err := f.Seek(s.Offset, io.SeekStart); err != nil {
		return err
	}
	start := time.Now()
	r := bufio.NewReaderSize(f, 256<<10)
	var read int64
	for read < maxBytes && time.Since(start) < deadline {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break // EOF or a partly written last line: count it next time
		}
		read += int64(len(line))
		s.Offset += int64(len(line))
		s.add(line, item)
	}
	s.CatchingUp = read >= maxBytes || time.Since(start) >= deadline
	s.Updated = time.Now().UTC()
	return nil
}

func (s *SessionUsage) add(line []byte, item string) {
	c, ok := ParseCall(line)
	if !ok || c.Sidechain || s.seen(c.ID) {
		return
	}
	u := c.Units()
	s.Units += u
	s.Calls++
	s.PeakCtx = max(s.PeakCtx, c.Context())
	if item != "" {
		if s.ByItem == nil {
			s.ByItem = map[string]float64{}
		}
		s.ByItem[item] += u
	}
}

// seen remembers the last few call ids. Lines of one call are adjacent, so a
// short window dedupes them across update boundaries.
func (s *SessionUsage) seen(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range s.RecentIDs {
		if r == id {
			return true
		}
	}
	s.RecentIDs = append(s.RecentIDs, id)
	if len(s.RecentIDs) > 8 {
		s.RecentIDs = s.RecentIDs[len(s.RecentIDs)-8:]
	}
	return false
}
