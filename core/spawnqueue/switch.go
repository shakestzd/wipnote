package spawnqueue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/filelock"
)

func SwitchCaller(path, from, to, id string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	release, err := filelock.GuardStrict(path)
	if err != nil {
		return err
	}
	defer release()
	entries, err := List(path)
	if err != nil {
		return err
	}
	changed := false
	for i := range entries {
		e := &entries[i]
		if !e.Unknown && e.State == StateWaiting && e.Spec.CallerSession == from {
			e.Reassign(to, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return WriteLocked(path, entries)
}

func (r *Request) Reassign(to, id string) {
	r.Spec.CallerSession, r.Spec.CallerLabel, r.SwitchID = to, "", id
}

func WriteLocked(path string, entries []Entry) error {
	var buf bytes.Buffer
	for _, e := range entries {
		line := e.Raw
		if !e.Unknown {
			var err error
			if line, err = json.Marshal(e.Request); err != nil {
				return fmt.Errorf("spawn queue: %w", err)
			}
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return filelock.WriteFileAtomic(path, buf.Bytes(), 0o600)
}
