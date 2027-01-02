package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

// Unreadable names a file, or the lines in it, that a figure leaves out.
type Unreadable struct {
	Path  string `json:"path"`
	Line  int    `json:"first_line,omitempty"` // 0: the whole file
	Lines int    `json:"lines,omitempty"`
	Error string `json:"error"`
}

func (u Unreadable) String() string {
	if u.Lines == 0 {
		return u.Path + ": " + u.Error
	}
	return fmt.Sprintf("%s: %d line(s), the first is line %d: %s", u.Path, u.Lines, u.Line, u.Error)
}

// noteLine counts one more line that could not be read.
func (u *Unreadable) noteLine(line int, err error) {
	if u.Lines == 0 {
		u.Line, u.Error = line, err.Error()
	}
	u.Lines++
}

// readRecords reads one JSON record per line. valid says what a usable record
// needs. A log that does not exist yet has no records and is no problem.
func readRecords[T any](path string, valid func(T) error) ([]T, []Unreadable) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []Unreadable{{Path: path, Error: err.Error()}}
	}
	defer f.Close()
	var out []T
	bad := Unreadable{Path: path}
	err = eachLine(f, func(n int, line []byte) {
		var r T
		err := json.Unmarshal(line, &r)
		if err == nil {
			err = valid(r)
		}
		if err != nil {
			bad.noteLine(n, err)
			return
		}
		out = append(out, r)
	})
	var all []Unreadable
	if bad.Lines > 0 {
		all = append(all, bad)
	}
	if err != nil {
		all = append(all, Unreadable{Path: path, Error: err.Error()})
	}
	return out, all
}

// eachLine calls fn with every line of r, numbered from 1, whatever its length.
func eachLine(r io.Reader, fn func(n int, line []byte)) error {
	br := bufio.NewReaderSize(r, 256<<10)
	for n := 1; ; n++ {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			fn(n, line)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// appendRecord adds one line to a log that every session shares. A container
// worker writes only files it alone owns, so there it does nothing.
func appendRecord(path string, r any) error {
	if containerwrite.Active() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Close())
}
