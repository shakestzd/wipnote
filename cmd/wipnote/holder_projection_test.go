package main

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/db/dbtest"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

func currentProjection(db *sql.DB, dir string) (string, error) {
	if _, _, bad := reindexClaimEpisodes(db, dir, false); bad != 0 {
		return "", fmt.Errorf("reindex errors %d", bad)
	}
	reindexActiveWorkItems(db, false)
	var owner string
	var n int
	err := db.QueryRow("SELECT count(*),coalesce(min(session_id),'') FROM active_work_items WHERE work_item_id='item'").Scan(&n, &owner)
	if err == nil && n != 1 {
		return "", fmt.Errorf("got %d owners", n)
	}
	return owner, err
}

func TestReviewProjection(t *testing.T) {
	for _, step := range []string{"holder", "open"} {
		t.Run(step, func(t *testing.T) {
			dir := t.TempDir()
			s := claimledger.NewStore(dir)
			a, _, err := s.Open("a", claimledger.Episode{SessionID: "a", AgentID: "root", WorkItemID: "item"})
			if err != nil {
				t.Fatal(err)
			}
			stop := errors.New("interrupted")
			_, _, err = s.Open("b", claimledger.Episode{SessionID: "b", AgentID: "root", WorkItemID: "item"}, claimledger.Sharing{Transfer: a.ID, After: func(at string) error {
				if at == step {
					return stop
				}
				return nil
			}})
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
			db, err := dbtest.Open(filepath.Join(t.TempDir(), "p.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if got, err := currentProjection(db, dir); err != nil || got != "b" {
				t.Fatal(got, err)
			}
		})
	}
}

func TestProjectionDuringFold(t *testing.T) {
	dir := t.TempDir()
	s := claimledger.NewStore(dir)
	db, err := dbtest.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e, _, err := s.Open("a", claimledger.Episode{SessionID: "a", AgentID: "root", WorkItemID: "item"})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	defer func() { close(stop); <-done }()
	go func() {
		defer close(done)
		for {
			if _, err := currentProjection(db, dir); err != nil {
				t.Error(err)
				return
			}
			rows, err := s.ReadActiveShards()
			if err != nil || len(rows) != 1 {
				t.Error(rows, err)
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	for i := 0; i < 16; i++ {
		sid := fmt.Sprintf("worker-%d", i)
		next := claimledger.Episode{ID: sid, SessionID: sid, RootSessionID: sid, AgentID: "root", WorkItemID: "item", StartedAt: time.Now()}
		if n, err := s.MergeOwnShard(filepath.Base(s.ShardPath(sid)), []claimledger.Episode{next}, claimledger.Sharing{Transfer: e.ID}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		e = next
	}
}

func TestStartReportsTakeover(t *testing.T) {
	dir := newDelegateClaimDir(t)
	s := claimledger.NewStore(dir)
	now := time.Now()
	sessions := sessionledger.NewStore(dir)
	if _, err := sessions.Open(sessionledger.Record{SessionID: dgOther, Harness: "claude", ProjectDir: ".", StartedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	dgOpenEpisode(t, dir, dgOther)
	if err := sessions.Close(dgOther, now); err != nil {
		t.Fatal(err)
	}
	diag := captureQuestionStderr(t)
	if !recordOpen(nil, s, dgCaller, "", dgItem, now, s.Open, claimledger.Sharing{TakeoverDead: true}) {
		t.Error("start failed")
	}
	if !strings.Contains(diag.String(), "ended session "+dgOther) {
		t.Fatal(diag.String())
	}
}
