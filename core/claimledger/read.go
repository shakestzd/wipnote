package claimledger

import "os"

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
		eps, readErr := ReadFile(f)
		if readErr != nil {
			if os.IsNotExist(readErr) {
				continue
			}
			return nil, readErr
		}
		out = append(out, eps...)
	}
	sortEpisodes(out)
	return out, nil
}

// ReadShard returns the episodes recorded for one root session.
func (s *Store) ReadShard(rootSessionID string) ([]Episode, error) {
	return readShard(s.ShardPath(rootSessionID))
}

func readShard(path string) ([]Episode, error) {
	eps, err := ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return eps, nil
}
