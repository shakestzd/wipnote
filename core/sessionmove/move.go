// Package sessionmove records routing decisions independently of the work they move.
package sessionmove

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

type Move struct {
	ID, From, To string
	At, Offer    time.Time
	Named        bool
}

func path(dir string) string { return filepath.Join(dir, "session-switches.json") }

func Read(dir string) (map[string]Move, error) {
	moves := make(map[string]Move)
	b, err := os.ReadFile(path(dir))
	if errors.Is(err, os.ErrNotExist) {
		if _, bad := os.Stat(path(dir) + ".corrupt"); bad == nil {
			return nil, errors.New("restore the damaged session switch index")
		}
		return moves, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(b, &moves) != nil || moves == nil {
		return nil, damaged(dir, b)
	}
	cutoff := time.Now().Add(-90 * 24 * time.Hour)
	for key, m := range moves {
		if m.From != key || !m.valid() {
			return nil, damaged(dir, b)
		}
		if m.At.Before(cutoff) {
			delete(moves, key)
		}
	}
	return moves, nil
}

func (m Move) valid() bool {
	return m.ID != "" && !m.At.IsZero() && m.From != "" && m.To != "" && m.From != m.To
}

// Preserve the original bytes even if a later repair replaces the index.
func damaged(dir string, b []byte) error {
	bad := path(dir) + ".corrupt"
	if _, err := os.Stat(bad); errors.Is(err, os.ErrNotExist) {
		if err := filelock.WriteFileAtomic(bad, b, 0600); err != nil {
			return fmt.Errorf("cannot preserve damaged switch index: %w", err)
		}
	}
	return fmt.Errorf("damaged session switch index saved at %s. Restore the index before switching", bad)
}

// Destination follows successive handoffs without looping over a damaged index.
func Destination(moves map[string]Move, from string) Move {
	var last Move
	for range len(moves) {
		m, ok := moves[from]
		if !ok {
			return last
		}
		last, from = m, m.To
	}
	if _, cycle := moves[from]; cycle {
		return Move{}
	}
	return last
}

// Save publishes one complete routing decision.
func Save(dir string, m Move) error {
	if !m.valid() {
		return errors.New("incomplete session switch")
	}
	return WithRoutes(dir, func(moves map[string]Move) error {
		if old, ok := moves[m.From]; ok {
			if old.ID == m.ID && old.To == m.To {
				return nil
			}
			return errors.New("session already has a successor")
		}

		moves[m.From] = m
		b, err := json.Marshal(moves)
		if err != nil {
			return err
		}
		return filelock.WriteFileAtomic(path(dir), b, 0600)
	})
}

// WithRoutes serializes route changes.
func WithRoutes(dir string, fn func(map[string]Move) error) error {
	release, err := filelock.GuardStrict(path(dir))
	if err != nil {
		return err
	}
	defer release()
	moves, err := Read(dir)
	if err != nil {
		return err
	}
	return fn(moves)
}
