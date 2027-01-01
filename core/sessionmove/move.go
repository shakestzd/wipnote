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
	err = json.Unmarshal(b, &moves)
	return moves, err
}

// Save publishes one routing decision. Watch delivery serializes against it.
func Save(dir string, m Move) error {
	return WithRoutes(dir, func(moves map[string]Move) error {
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
