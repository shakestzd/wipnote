package claimledger

import (
	"testing"
	"time"
)

func TestTaskSwitchBack(t *testing.T) {
	s := NewStore(t.TempDir())
	at := time.Unix(100, 0)
	mustOpen(t, s, "s", "s", "root", "a", at)
	mustOpen(t, s, "s", "s", "root", "b", at.Add(time.Second))
	mustOpen(t, s, "s", "s", "root", "a", at)
	rows, err := s.ReadShard("s")
	if err != nil || len(rows) != 3 || rows[0].Outcome != OutcomeReleased || !rows[0].EndedAt.Equal(rows[2].StartedAt) || !rows[1].IsOpen() || !rows[2].IsOpen() || !rows[2].StartedAt.After(rows[1].StartedAt) {
		t.Fatal(rows, err)
	}
	mustOpen(t, s, "s", "s", "child", "b", at.Add(time.Hour))
	if e, w, err := s.Open("s", Episode{SessionID: "s", AgentID: "root", WorkItemID: "a"}); err != nil || w || e.ID != rows[2].ID {
		t.Fatal(e, w, err)
	}
}

func TestCloseEmptyItemKeepsCurrent(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "s", "s", "root", "a", time.Now())
	if _, err := s.Close("s", "s", "root", "", OutcomeReleased, time.Now()); err != ErrNoOpenEpisode {
		t.Fatal("empty item matched current claim", err)
	}
}
