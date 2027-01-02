package claimledger

import (
	"os"
	"path/filepath"
	"slices"
)

// ReadAll returns every episode across shards and the archive.
func (s *Store) ReadAll() ([]Episode, error) {
	rows, _, _, err := s.Projection()
	return rows, err
}

// Projection supplies history and the current holder snapshot with audit paths.
// A newly published holder can precede creation of its session shard.
func (s *Store) Projection() ([]Episode, map[string]string, int, error) {
	files, err := s.Files()
	if err != nil {
		return nil, nil, 0, err
	}
	var rows []Episode
	sources := map[string]string{}
	for _, path := range files {
		eps, err := readShard(path)
		if err != nil {
			return nil, nil, len(files), err
		}
		for _, e := range eps {
			sources[e.ID] = path
		}
		rows = append(rows, eps...)
	}
	rows, err = s.history(rows, "")
	for _, e := range rows {
		if e.IsOpen() {
			sources[e.ID] = filepath.Join(s.dir, shardPrefix+slugify(e.RootSessionID)+".html")
		}
	}
	return rows, sources, len(files), err
}

// ForSession returns current claims across all roots plus this session's
// history. Other roots' audit files never participate in owner selection.
func (s *Store) ForSession(session string) ([]Episode, error) {
	rows, err := readShard(s.ShardPath(session))
	if err != nil {
		return nil, err
	}
	archive, err := readShard(s.ArchivePath())
	if err != nil {
		return nil, err
	}
	for _, e := range archive {
		if e.SessionID == session {
			rows = append(rows, e)
		}
	}
	return s.history(rows, "")
}

// ReadActiveShards returns current claims from item holders only.
func (s *Store) ReadActiveShards() ([]Episode, error) {
	rows, err := s.history(nil, "")
	return slices.DeleteFunc(rows, func(e Episode) bool { return !e.IsOpen() }), err
}

// history overlays the last atomic decision, including a missing audit write.
func (s *Store) history(rows []Episode, root string) ([]Episode, error) {
	hs, err := s.holders()
	if err != nil {
		return nil, err
	}
	byID := map[string]Episode{}
	for _, e := range rows {
		if !e.IsOpen() {
			byID[e.ID] = e
		}
	}
	for _, h := range hs {
		for _, e := range append(h.Closed, h.Active...) {
			if root == "" || e.RootSessionID == root {
				byID[e.ID] = e
			}
		}
	}
	rows = nil
	for _, e := range byID {
		rows = append(rows, e)
	}
	sortEpisodes(rows)
	return rows, nil
}

func readFiles(files []string) ([]Episode, error) {
	var out []Episode
	for _, f := range files {
		eps, readErr := readRows(f)
		if readErr != nil {
			if os.IsNotExist(readErr) {
				continue
			}
			return nil, readErr
		}
		out = append(out, eps...)
	}
	sortEpisodes(out)
	return visibleClaims(out, out), nil
}

// ReadShard returns the episodes recorded for one root session.
func (s *Store) ReadShard(rootSessionID string) ([]Episode, error) {
	path := s.ShardPath(rootSessionID)
	rows, err := readShard(path)
	if err != nil {
		return nil, err
	}
	return s.history(rows, rootSessionID)
}

func readShard(path string) ([]Episode, error) {
	eps, err := readRows(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return eps, nil
}

// Internal writers retain staged rows. Readers see only the source until
// its atomic release, even if the transferring process stops between writes.
func visibleShard(path string, rows []Episode) ([]Episode, error) {
	var sources []Episode
	seen := map[string]bool{}
	for _, e := range rows {
		if !e.IsOpen() || e.PreviousID == "" || seen[e.PreviousRoot] {
			continue
		}
		seen[e.PreviousRoot] = true
		prior, err := readShard(filepath.Join(filepath.Dir(path), shardPrefix+slugify(e.PreviousRoot)+".html"))
		if err != nil {
			return nil, err
		}
		sources = append(sources, prior...)
	}
	return visibleClaims(rows, sources), nil
}

func visibleClaims(rows, sources []Episode) []Episode {
	open := map[string]bool{}
	for _, e := range sources {
		if e.IsOpen() {
			open[e.ID] = true
		}
	}
	return slices.DeleteFunc(rows, func(e Episode) bool { return e.IsOpen() && open[e.PreviousID] })
}
