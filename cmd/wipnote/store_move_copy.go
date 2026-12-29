package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
)

// How store files get from a project's folder to the app store: a whole copy
// that makes the app store, and later runs that take in what it lacks.

// storeMovePasses is how often the copy looks for changes before it gives up.
const storeMovePasses = 5

// storeMoveBetweenPasses runs after each pass of the copy. A test changes the
// store there.
var storeMoveBetweenPasses = func(pass int) {}

// storeMoveFiles lists the files of the store folder src, relative to it.
// Runtime files are not copied, so they come apart. A symbolic link in the store is an error: its
// target can lie anywhere, so the owner decides what the store should hold.
func storeMoveFiles(src string) (files, runtime []string, err error) {
	// WalkDir does not follow a link given as its root, and a store folder can
	// be a link itself.
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", src, err)
	}
	var links []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if errors.Is(werr, fs.ErrNotExist) && path != root {
			return nil // a running process removed it
		}
		if werr != nil {
			return werr
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			links = append(links, rel)
		case d.IsDir():
		case skipRuntimeEntry(d):
			runtime = append(runtime, rel)
		default:
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", src, err)
	}
	if len(links) > 0 {
		return nil, nil, fmt.Errorf("%s holds symbolic links, which a move does not follow: %s; replace each with the file it points to, or remove it", src, strings.Join(links, ", "))
	}
	return files, runtime, nil
}

// copyStore makes dst hold what the store folder src holds. A running process
// can write to src meanwhile, so it compares again until a pass finds nothing.
func copyStore(src, dst string) error {
	var changed []string
	for pass := 1; pass <= storeMovePasses; pass++ {
		var err error
		if changed, err = syncStore(src, dst); err != nil || len(changed) == 0 {
			return err
		}
		storeMoveBetweenPasses(pass)
	}
	return fmt.Errorf("%s still changes after %d passes (%s); close the wipnote sessions of this project and run the command again", src, storeMovePasses, strings.Join(changed, ", "))
}

// syncStore is one pass of copyStore. It returns the files it had to change
// in dst, which no process uses yet.
func syncStore(src, dst string) ([]string, error) {
	files, _, err := storeMoveFiles(src)
	if err != nil {
		return nil, err
	}
	var changed []string
	inSrc := map[string]bool{}
	for _, rel := range files {
		inSrc[rel] = true
		from, to := filepath.Join(src, rel), filepath.Join(dst, rel)
		if same, serr := sameContent(from, to); serr == nil && same {
			continue
		}
		changed = append(changed, rel)
		if err := os.Remove(to); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		// A file that is gone again is settled by the next pass.
		if _, err := copyNewFile(from, to); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("copy %s: %w", rel, err)
		}
	}
	copies, _, err := storeMoveFiles(dst)
	if err != nil {
		return nil, err
	}
	for _, rel := range copies {
		if inSrc[rel] {
			continue
		}
		changed = append(changed, rel)
		if err := os.Remove(filepath.Join(dst, rel)); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

// errNotRegular is what readRegular returns for a folder, a pipe or a socket.
var errNotRegular = errors.New("not a regular file")

// readRegular reads a regular file. Opening a named pipe would wait for a writer.
func readRegular(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, errNotRegular)
	}
	return os.ReadFile(path)
}

// sameContent reports whether two files hold the same bytes. Two files that
// both do not exist are the same.
func sameContent(a, b string) (bool, error) {
	da, erra := readRegular(a)
	db, errb := readRegular(b)
	if errors.Is(erra, fs.ErrNotExist) && errors.Is(errb, fs.ErrNotExist) {
		return true, nil
	}
	if err := errors.Join(erra, errb); err != nil {
		return false, err
	}
	return bytes.Equal(da, db), nil
}

// takeInStoreFiles brings what the old store folder holds and the store in
// storeDir lacks into that store: whole files, and the tail of a file that
// grew. It never overwrites, and names each file that differs.
func takeInStoreFiles(w io.Writer, folder, storeDir string) error {
	files, _, err := storeMoveFiles(folder)
	if err != nil {
		return err
	}
	var taken []string
	for _, rel := range files {
		if rel == ".gitignore" || rel == "styles.css" {
			continue // wipnote writes these itself in every store
		}
		state, err := copyOrCompare(filepath.Join(folder, rel), filepath.Join(storeDir, rel))
		if err != nil {
			return fmt.Errorf("take in %s from %s: %w", rel, folder, err)
		}
		switch state {
		case storeFileCopied, storeFileGrown:
			taken = append(taken, rel)
			fmt.Fprintf(w, "  took in %s\n", rel)
		case storeFileDiffers:
			fmt.Fprintf(w, "  differs, and the app store's copy stays: %s\n", rel)
		}
	}
	if len(taken) == 0 {
		return nil
	}
	if err := commitStoreFiles(filepath.Dir(storeDir), "Take in records from the project's old store folder", taken); err != nil {
		fmt.Fprintf(w, "  warning: the files are copied but the store commit failed: %v\n", err)
	}
	return nil
}

// storeFileState is what copyOrCompare found and did for one old file.
type storeFileState int

const (
	storeFileSame    storeFileState = iota // the app store holds the same bytes
	storeFileCopied                        // the app store lacked the file
	storeFileGrown                         // the app store's copy took the old file's tail
	storeFileDiffers                       // the two files differ and nothing changed
)

// copyOrCompare copies from to to when to does not exist. When to holds the
// first bytes of from and nothing else, it appends the rest: a process from
// before the move appended to the old file after the copy, as the telemetry
// collector does with events.ndjson. Otherwise it says whether the two files
// differ, and changes neither.
func copyOrCompare(from, to string) (storeFileState, error) {
	if copied, err := copyNewFile(from, to); err != nil || copied {
		return storeFileCopied, err
	}
	old, err := os.ReadFile(from)
	if err != nil {
		return storeFileSame, err
	}
	state, _, err := compareToOld(old, to)
	if err != nil || state != storeFileGrown {
		return state, err
	}
	// The collector and a move can both carry the same tail over.
	release := filelock.Guard(to)
	defer release()
	state, have, err := compareToOld(old, to)
	if err != nil || state != storeFileGrown {
		return state, err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return state, err
	}
	if _, err := out.Write(old[have:]); err != nil {
		out.Close()
		return state, err
	}
	return state, out.Close()
}

// compareToOld compares the file at to with the old file's content, and says
// how many bytes to holds. It is grown when to is a start of old. An empty to
// differs, because every file starts with nothing.
func compareToOld(old []byte, to string) (storeFileState, int, error) {
	now, err := os.ReadFile(to)
	switch {
	case err != nil:
		return storeFileSame, 0, err
	case bytes.Equal(old, now):
		return storeFileSame, len(now), nil
	case len(now) == 0 || !bytes.HasPrefix(old, now):
		return storeFileDiffers, len(now), nil
	}
	return storeFileGrown, len(now), nil
}
