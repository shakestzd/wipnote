package spawnqueue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

// List reads the queue in order. It takes no lock: the file is only ever
// replaced whole.
func List(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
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
	e := Entry{Raw: append([]byte(nil), line...)}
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
