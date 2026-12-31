package db

import "github.com/shakestzd/wipnote/core/claimledger"

// CurrentClaim is the newest open claim of agentID in session, or the root
// agent's when agentID holds none. The prompt and the commands both ask it, so
// they name the same item.
func CurrentClaim(rows []claimledger.Episode, session, agentID string) claimledger.Episode {
	if e := claimledger.LatestOpen(rows, session, NormaliseAgentID(agentID)); e.ID != "" {
		return e
	}
	return claimledger.LatestOpen(rows, session, AgentRootSentinel)
}
