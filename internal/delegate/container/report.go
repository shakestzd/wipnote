package container

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// Report prints one line for each thing a fold could not apply, to w or to
// standard error when w is nil. A fold never fails its caller, so this is how
// the person who ran it learns of a refused claim or an unreadable file.
func Report(w io.Writer, err error) {
	if w == nil {
		w = os.Stderr
	}
	for _, e := range leaves(err) {
		fmt.Fprintf(w, "wipnote: %v\n", e)
	}
}

// labelRun names the run in each error that err joins.
func labelRun(run string, err error) error {
	var out error
	for _, e := range leaves(err) {
		out = errors.Join(out, fmt.Errorf("worker run %s: %w", run, e))
	}
	return out
}

// leaves flattens joined errors.
func leaves(err error) []error {
	if err == nil {
		return nil
	}
	many, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return []error{err}
	}
	var out []error
	for _, e := range many.Unwrap() {
		out = append(out, leaves(e)...)
	}
	return out
}
