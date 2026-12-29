package config

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
)

type unsafeLine struct {
	line int
	why  string
}

func (e unsafeLine) Error() string { return fmt.Sprintf("line %d %s", e.line, e.why) }

// fileError names the file, and the line when it is known.
type fileError struct {
	path string
	line int
	why  string
}

func (e fileError) Error() string {
	if e.line > 0 {
		return e.path + ":" + strconv.Itoa(e.line) + ": " + e.why
	}
	return e.path + ": " + e.why
}

func (e fileError) reason() string {
	if e.line > 0 {
		return unsafeLine{e.line, e.why}.Error()
	}
	return e.why
}

// wrap puts the file, and the line when there is one, before err.
func (e Entry) wrap(err error) error {
	var at unsafeLine
	switch {
	case err == nil:
		return nil
	case errors.As(err, &at):
		return fileError{e.Path, at.line, at.why}
	}
	return fileError{e.Path, 0, errorText(err)}
}

func missing(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// errorText is the reason without the path, which the entry already has.
func errorText(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}
