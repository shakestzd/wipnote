package claimledger

import (
	"os"
	"path/filepath"
	"slices"
)

// ReadAll returns every episode across shards and the archive.
func (s *Store) ReadAll() ([]Episode, error) {
	files, err := s.Files()
	if err != nil {
		return nil, err
	}
	return readFiles(files)
}

// ReadActiveShards omits the archive, which contains only ended claims.
func (s *Store) ReadActiveShards() ([]Episode, error) {
	files, err := s.Shards()
	if err != nil {
		return nil, err
	}
	return readFiles(files)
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
	return visibleShard(path, rows)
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
