package hooks

import (
	"path/filepath"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/harness"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

func sessionRootAgent(projectDir, sessionID string) string {
	rec, found, err := sessionledger.NewStore(filepath.Join(projectDir, ".wipnote")).Get(sessionID)
	if err == nil && found {
		if cfg := harness.GetByAgentID(rec.Harness); cfg != nil {
			return cfg.AgentID
		}
	}
	return db.AgentRootSentinel
}

// Prefer the root agent's own claim before looking across the family.
func canonicalFamilyActiveWorkItem(projectDir, sessionID string) string {
	if projectDir == "" || sessionID == "" {
		return ""
	}
	store := claimledger.NewStore(filepath.Join(projectDir, ".wipnote"))
	rows, _ := store.ReadShard(sessionID)
	if e := db.CurrentClaim(rows, sessionID, sessionRootAgent(projectDir, sessionID)); e.ID != "" {
		return e.WorkItemID
	}
	members := sessionFamilyMembers(projectDir, sessionID)
	var newest claimledger.Episode
	for shard := range members {
		episodes := rows
		if shard != sessionID {
			episodes, _ = store.ReadShard(shard)
		}
		for _, e := range episodes {
			if e.IsOpen() && e.WorkItemID != "" && members[e.SessionID] && e.StartedAt.After(newest.StartedAt) {
				newest = e
			}
		}
	}
	return newest.WorkItemID
}

// sessionFamilyMembers returns the set of sessions in sessionID's family: the
// family root plus every session the family index registers under it. A
// session with no family entry is its own root.
func sessionFamilyMembers(projectDir, sessionID string) map[string]bool {
	if projectDir == "" || sessionID == "" {
		return nil
	}
	family := agent.SessionFamilyFor(projectDir, sessionID)
	if family == "" {
		family = sessionID
	}
	members := map[string]bool{family: true, sessionID: true}
	idx, _ := agent.ReadSessionFamilyIndex(projectDir)
	for s, f := range idx {
		if f == family {
			members[s] = true
		}
	}
	return members
}
