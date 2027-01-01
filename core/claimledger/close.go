package claimledger

import (
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

func (s *Store) CloseForSwitch(rootSessionID, sessionID, agentID, workItemID string, outcome Outcome, endedAt time.Time, switchID string) (Episode, error) {
	if !outcome.valid() {
		return Episode{}, fmt.Errorf("claimledger: invalid outcome %q", outcome)
	}
	if endedAt.IsZero() {
		endedAt = time.Now().UTC()
	}

	path := s.ShardPath(rootSessionID)
	release := filelock.Guard(path)
	defer release()

	episodes, err := readShard(path)
	if err != nil {
		return Episode{}, err
	}
	idx := latestOpen(episodes, sessionID, agentID, &workItemID)
	if idx < 0 {
		return Episode{}, ErrNoOpenEpisode
	}

	if endedAt.Before(episodes[idx].StartedAt) {
		endedAt = episodes[idx].StartedAt
	}
	episodes[idx].EndedAt = endedAt
	episodes[idx].Outcome = outcome
	if switchID != "" {
		episodes[idx].SwitchID = switchID
	}
	if err := writeAllLocked(path, episodes); err != nil {
		return Episode{}, err
	}
	s.notify(path, "release")
	return episodes[idx], nil
}
