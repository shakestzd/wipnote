// Package sessionmove records routing decisions independently of the work they move.
package sessionmove

import (
	"encoding/json"
	"errors"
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
		return moves, nil
	}
	if err != nil {
		return nil, err
	}
	// A torn or null index must not break hooks or block a new switch.
	if json.Unmarshal(b, &moves) != nil || moves == nil {
		return map[string]Move{}, nil
	}
	cutoff := time.Now().Add(-90 * 24 * time.Hour)
	for key, m := range moves {
		if m.From != key || m.To == "" || m.To == key || (!m.At.IsZero() && m.At.Before(cutoff)) {
			delete(moves, key)
		}
	}
	return moves, nil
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

// Save publishes one routing decision. Watch delivery serializes against it.
func Save(dir string, m Move) error {
	return WithRoutes(dir, func(moves map[string]Move) error {
		if old, ok := moves[m.From]; ok {
			if old.ID == m.ID && old.To == m.To {
				return nil
			}
			return errors.New("session already has a successor")
		}
		if m.At.IsZero() {
			m.At = time.Now().UTC()
		}
		moves[m.From] = m
		b, err := json.Marshal(moves)
		if err != nil {
			return err
		}
		return filelock.WriteFileAtomic(path(dir), b, 0600)
	})
}

// WithRoutes keeps the destination stable while a notice is accepted.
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
