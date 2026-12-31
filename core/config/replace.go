package config

import (
	"errors"
	"fmt"
	"os"
)

// errChanged reports a write by another program. Its content is still in place.
var errChanged = errors.New("another program changed this file; nothing was written, so run the command again")

// Tests replace these to write as another program does, at the worst moment.
var (
	exchange = exchangeFiles
	moveFile = (*os.Root).Rename
	linkFile = (*os.Root).Link
)

// replace puts next in rel when rel still holds live.
//
// Go has no rename that compares first, so it compares just before, and then
// swaps the two files in one step. The swap keeps the replaced file, whose
// content is compared again: when another program wrote in between, a second
// swap puts its file back.
//
// One case stays open. A program that opened the old file before the swap and
// writes to it after the second comparison writes to a file without a name,
// and that edit is lost. The backup holds the content from before it.
func (p place) replace(rel string, live, next []byte) error {
	dir, name, err := p.parent(rel, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := writable(dir, name)
	if err != nil {
		return err
	}
	tmp, err := writeNew(dir, next, info.Mode().Perm())
	if err != nil {
		return err
	}
	if !holds(dir, name, live) {
		return errors.Join(errChanged, dir.Remove(tmp))
	}
	if err := exchange(dir, tmp, name); err != nil {
		return errors.Join(fmt.Errorf("replace the file in one step: %w", err), dir.Remove(tmp))
	}
	if !holds(dir, tmp, live) {
		return undoSwap(dir, tmp, name, next)
	}
	if err := dir.Remove(tmp); err != nil {
		return err
	}
	if !holds(dir, name, next) {
		return errors.New("another program wrote this file right after the change, and its content is in place")
	}
	return nil
}

// undoSwap gives name back the content another program wrote, now in tmp.
func undoSwap(dir *os.Root, tmp, name string, next []byte) error {
	if err := exchange(dir, tmp, name); err != nil {
		return fmt.Errorf("another program changed this file, and its content is now in %s beside it: %w", tmp, err)
	}
	if !holds(dir, tmp, next) {
		return fmt.Errorf("another program changed this file twice; the later content is in %s beside it", tmp)
	}
	return errors.Join(errChanged, dir.Remove(tmp))
}

// remove deletes rel when it still holds live. It moves the file aside first,
// so the content it compares is the content it deletes.
func (p place) remove(rel string, live []byte) error {
	dir, name, err := p.parent(rel, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	if _, err := writable(dir, name); err != nil {
		return err
	}
	if !holds(dir, name, live) {
		return errChanged
	}
	aside := tempName()
	if err := moveFile(dir, name, aside); err != nil {
		return err
	}
	if holds(dir, aside, live) {
		return dir.Remove(aside)
	}
	// Link never replaces a file, so a newer one at name survives.
	if err := dir.Link(aside, name); err != nil {
		return fmt.Errorf("another program changed this file, and its content is now in %s beside it: %w", aside, err)
	}
	return errors.Join(errChanged, dir.Remove(aside))
}
