package hooks

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/harness"
)

// LaunchWorkItemEnv names the work item a launcher started for the session it
// is about to run. Only the Antigravity launcher sets it.
const LaunchWorkItemEnv = "WIPNOTE_LAUNCH_WORK_ITEM"

// LaunchSessionEnv identifies the session that started the launch item.
const LaunchSessionEnv = "WIPNOTE_LAUNCH_SESSION"

// ClaimLaunchWorkItem opens a claim on the launch work item for an Antigravity
// conversation that has never held a claim.
//
// bug-46edc37b: `wipnote antigravity --work-item` starts the item before agy
// runs, so that claim sits under the launcher's session. agy has no session id
// until its first prompt, and the work item guard looks for a claim under the
// conversation id. It found none and denied every file edit.
//
// A conversation that already has a claim row is left alone, open or closed.
// Otherwise a later prompt would claim the launch item again after the agent
// completed it or moved to another item.
func ClaimLaunchWorkItem(projectDir, sessionID string) {
	item := strings.TrimSpace(os.Getenv(LaunchWorkItemEnv))
	if item == "" || projectDir == "" || sessionID == "" {
		return
	}
	if agent.DetectEnvHarness() != agent.HarnessAntigravity {
		return
	}
	if delegateNested(projectDir) {
		return // an agy that a worker's tool call started inherits the item, not the claim
	}
	store := claimledger.NewStore(filepath.Join(projectDir, ".wipnote"))
	episodes, err := store.ReadShard(sessionID)
	if err != nil {
		return
	}
	for _, e := range episodes {
		if e.SessionID == sessionID {
			return
		}
	}
	// A failed write leaves the session with no claim, and the guard then
	// names the fix. The prompt itself must not fail on it.
	_, _, _ = store.Open(sessionID, claimledger.Episode{
		WorkItemID:    item,
		SessionID:     sessionID,
		RootSessionID: sessionID,
		AgentID:       harness.GetByHooksHarness(harness.HooksAntigravity).AgentID,
	}, claimledger.Sharing{Launcher: os.Getenv(LaunchSessionEnv)})
}
