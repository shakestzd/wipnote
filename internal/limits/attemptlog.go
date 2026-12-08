package limits

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	attemptLogFile  = "refresh.log"
	attemptLogLines = 200
)

// LogAttempt adds one line about a probe attempt to refresh.log and keeps its
// last attemptLogLines lines. The caller holds the probe lock.
func (s *Store) LogAttempt(at time.Time, outcome string) error {
	path := filepath.Join(s.Dir, attemptLogFile)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	line := fmt.Sprintf("%s %s\n", at.UTC().Format(time.RFC3339), strings.Join(strings.Fields(outcome), " "))
	lines := bytes.SplitAfter(append(data, line...), []byte{'\n'})
	lines = lines[:len(lines)-1] // the empty piece after the last newline
	return replaceFile(path, bytes.Join(lines[max(0, len(lines)-attemptLogLines):], nil))
}
