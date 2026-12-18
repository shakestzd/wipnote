package sessionalias

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
)

// All is every readable alias record, by session ID. It only reads.
func (s *Store) All() (map[string]Record, error) {
	records, _, _, err := s.load()
	return records, err
}

// Find is the ID of every session called alias, in order. It fails when a
// record cannot be read, because that session may be called alias too. It waits
// for a naming in progress, so it never mixes names from before and after one.
func (s *Store) Find(alias string) ([]string, error) {
	if _, err := os.Lstat(s.dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil // no names yet, and a lookup creates no folder
	}
	release, err := s.lockNames()
	if err != nil {
		return nil, err
	}
	defer release()
	records, _, unread, err := s.load()
	if err != nil {
		return nil, err
	}
	if len(unread) > 0 {
		return nil, fmt.Errorf("cannot tell which session is called %q: %w", alias, errors.Join(unread...))
	}
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(records)) {
		if records[id].Alias == alias {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
