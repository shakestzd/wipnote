package main

import (
	"database/sql"
	"time"
)

func recordClaimEpisodeOpen(database *sql.DB, wipnoteDir, sessionID, agentID, workItemID string, startedAt time.Time) bool {
	store := claimLedgerStore(wipnoteDir)
	return recordOpen(database, store, sessionID, agentID, workItemID, startedAt, store.Open)
}
