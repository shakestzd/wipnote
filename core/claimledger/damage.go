package claimledger

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrDamagedHolder means an item's holder file does not parse, for example
// after a merge conflict. Nobody can claim that item until it is restored.
var ErrDamagedHolder = errors.New("invalid claim holder")

// OnDamage, when non-nil, receives each holder file that a read had to skip.
// cmd/wipnote reports it. It is a package seam for the reason OnCommit is one.
var OnDamage func(error)

// holdersIn reads every holder in dir. It skips and reports one it cannot
// read, so one bad file never hides the claims on other items.
func holdersIn(dir string) ([]holder, error) {
	good, damaged, err := scanHolders(dir)
	for _, d := range damaged {
		if OnDamage != nil {
			OnDamage(d)
		}
	}
	return good, err
}

func scanHolders(dir string) (good []holder, damaged []error, err error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "holder-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		h, err := readHolder(filepath.Join(dir, name))
		if err != nil {
			damaged = append(damaged, err)
			continue
		}
		good = append(good, h)
	}
	return good, damaged, nil
}

// Damaged lists the host holders that readers skip.
func (s *Store) Damaged() []error {
	_, damaged, _ := scanHolders(s.dir)
	return damaged
}

// MissingClaimError reports whether a skipped holder could hide a missing claim.
// Call only after searching the readable claims for this session.
func (s *Store) MissingClaimError() error { return errors.Join(s.Damaged()...) }
