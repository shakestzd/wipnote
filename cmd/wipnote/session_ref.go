package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/graph"
	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/observe/otel/retention"
)

// resolveSessionRef turns a session argument into a session ID. A known ID is
// itself; else a unique alias is its session; else ref is left as typed, so
// each command reports an unknown ID as it always has.
func resolveSessionRef(wipnoteDir, ref string) (string, error) {
	if ref == "" {
		return ref, nil
	}
	if id, err := storedID(wipnoteDir, ref); err != nil || id != "" {
		return id, err
	}
	if graph.IsSessionShapedID(ref) { // an ID by its shape, with nothing stored
		return ref, nil
	}
	matches, err := sessionalias.NewStore(wipnoteDir).Find(ref)
	if err != nil {
		return "", err
	}
	switch len(matches) {
	case 0:
		return ref, nil
	case 1: // an alias record can spell the ID in another case than the session does
		id, err := storedID(wipnoteDir, matches[0])
		if err == nil && id == "" { // the record went away since the search
			id = matches[0]
		}
		return id, err
	}
	return "", fmt.Errorf("alias %q names %d sessions; use an ID:\n  %s", ref, len(matches), strings.Join(matches, "\n  "))
}

// storedID is the one session ID that ref is on disk, or "" when nothing is
// stored. Two spellings are two sessions, and which one is meant is not a guess.
func storedID(wipnoteDir, ref string) (string, error) {
	ids, err := storedIDs(wipnoteDir, ref)
	switch {
	case err != nil:
		return "", err
	case len(ids) == 0:
		return "", nil
	case len(ids) == 1:
		return ids[0], nil
	}
	return "", fmt.Errorf("%q fits %d sessions; type the ID as one of:\n  %s", ref, len(ids), strings.Join(ids, "\n  "))
}

// storedIDs is every session ID that ref is on disk. An older session may have
// left only a folder, a page or an archive, and 'archive' and 'restore' act on
// those. A disk that ignores case finds 'Review' for 'review'. The ID is the
// stored spelling, because guards such as the active-session check compare it.
func storedIDs(wipnoteDir, ref string) ([]string, error) {
	var ids []string
	look := func(path, ext string, err error) error {
		name := ""
		if err == nil {
			name, err = storedName(path)
		}
		if err != nil {
			return fmt.Errorf("look for session %q: %w", ref, err)
		}
		if name != "" {
			ids = append(ids, strings.TrimSuffix(name, ext))
		}
		return nil
	}
	// The folder comes first: retention writes the archive and then removes the
	// folder, so one of the two is always found.
	dir := retention.SessionDir(wipnoteDir, ref)
	if dir != "" { // else it is not a file name, and only the ledger can hold it
		if err := errors.Join(look(dir, "", nil), look(dir+".html", ".html", nil)); err != nil {
			return nil, err
		}
		archive, err := retention.FindArchive(wipnoteDir, ref)
		if err := look(archive, ".tar.gz", err); err != nil {
			return nil, err
		}
	}
	if _, found, err := sessionledger.NewStore(wipnoteDir).Get(ref); err != nil {
		return nil, err
	} else if found {
		ids = append(ids, ref)
	}
	// An alias record is no session. Its spelling counts only when nothing else
	// shows how the ID is spelled.
	if dir != "" && len(ids) == 0 {
		if err := look(filepath.Join(wipnoteDir, sessionalias.DirName, ref+".json"), ".json", nil); err != nil {
			return nil, err
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// storedName is the name of path as its folder lists it, or "" when nothing is
// there.
func storedName(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	typed := filepath.Base(path)
	if slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == typed }) {
		return typed, nil
	}
	for _, e := range entries {
		if other, err := e.Info(); err == nil && os.SameFile(info, other) {
			return e.Name(), nil
		}
	}
	return "", fmt.Errorf("cannot tell the stored name of %s", path)
}

// withSessionID runs a command on the session that ref names.
func withSessionID(ref string, run func(sessionID string) error) error {
	dir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	id, err := resolveSessionRef(dir, ref)
	if err != nil {
		return err
	}
	return run(id)
}
