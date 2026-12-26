package arch

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// errCardFileKept marks a write that saved the card but left its old file.
var errCardFileKept = errors.New("the card is saved in the ledger, but its old file was kept")

// beforeCardRemoval is a test seam: it runs once the card file is moved aside.
var beforeCardRemoval = func() {}

// removeMigratedFile removes a card file while it still holds the migrated bytes.
// An edit made since then is not in the ledger, so that file stays. The file is
// moved aside first: an editor that replaces it takes no lock, and a replacement
// must not be what gets removed.
func removeMigratedFile(path string, migrated []byte) error {
	aside := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".migrated-"+rand.Text()[:8])
	if err := os.Rename(path, aside); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("%w: %v", errCardFileKept, err)
	}
	beforeCardRemoval()
	current, err := os.ReadFile(aside)
	if err == nil && bytes.Equal(current, migrated) {
		err = os.Remove(aside)
		if _, statErr := os.Lstat(path); err == nil && statErr == nil {
			return fmt.Errorf("%w: %s was written again meanwhile, merge it by hand", errCardFileKept, path)
		}
		if err == nil {
			return nil
		}
	}
	// Link fails when a new file is at path, so neither version is lost.
	if linkErr := os.Link(aside, path); linkErr != nil {
		return fmt.Errorf("%w: it is now at %s: %v", errCardFileKept, aside, linkErr)
	}
	_ = os.Remove(aside)
	if err != nil {
		return fmt.Errorf("%w: %v", errCardFileKept, err)
	}
	return fmt.Errorf("%w: %s changed since it was read, merge it by hand", errCardFileKept, path)
}

// IsCardPath reports whether path is where a card file from before the ledger is
// kept. Other files under arch/ are not cards.
func IsCardPath(wipnoteDir, path string) bool {
	return filepath.Dir(path) == filepath.Join(wipnoteDir, "arch") && isCardFile(path)
}

// MissingCard returns the name of the first card file in relPaths that is gone
// from disk while the ledger does not hold its card, or "". Committing such a
// deletion would lose the card. A path is absolute or relative to the folder that
// holds the wipnote directory. committed returns the last committed content of a
// path, or nil when the last commit does not hold it: then no commit deletes it.
func MissingCard(wipnoteDir string, relPaths []string, committed func(path string) []byte) (string, error) {
	cards := map[string]bool{}
	loaded := false
	for _, p := range relPaths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(wipnoteDir), p)
		}
		if !IsCardPath(wipnoteDir, p) {
			continue
		}
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			continue
		}
		if !loaded {
			ledger, err := ReadLedger(filepath.Join(wipnoteDir, LedgerFilename))
			if err != nil && !os.IsNotExist(err) {
				return "", err
			}
			for _, card := range ledger {
				cards[card.Name] = true
			}
			loaded = true
		}
		content := committed(p)
		if content == nil {
			continue
		}
		name := cardSlugFromName(filepath.Base(p))
		// A card's own name can differ from its file's.
		if card, err := Parse(content); err == nil && card.Name != "" {
			name = card.Name
		}
		if !cards[name] {
			return name, nil
		}
	}
	return "", nil
}
