package main

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/sessionledger"
	"github.com/shakestzd/wipnote/core/workitem"
)

// initClaimLedgerCommitSeam installs the commit producer for canonical claim
// ledger writes. core/claimledger cannot import internal/commitqueue (core must
// not depend on internal), but every writer — CLI command and hook handler
// alike — runs inside this binary, so wiring the seam once at startup covers
// them all.
func initClaimLedgerCommitSeam() {
	claimledger.OnCommit = persistClaimLedgerWrite
	claimledger.OnDamage = reportDamagedHolder
}

// damagedSeen keeps one process from repeating a report on every read.
var damagedSeen sync.Map

// reportDamagedHolder names a claim file that readers skip. A harness takes
// any hook stderr as a hook error, so a hook logs it instead.
func reportDamagedHolder(err error) {
	if _, seen := damagedSeen.LoadOrStore(err.Error(), true); seen {
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		hooks.LogError("claim-ledger", "", err.Error())
		return
	}
	fmt.Fprintf(stderr, "Warning: the claims on one work item are unavailable: %v\n", err)
}

// persistClaimLedgerWrite records the claim ledger file for commit.
//
// COMMIT BATCHING: every episode mutation would otherwise be its own commit.
// The deferred artifact commit-queue already solves this and needed no changes:
// AppendCoalescingByRelPath drops older pending intents naming the same
// repo-relative path before appending the new one. One root session is one
// ledger file, so an entire session's claims and releases collapse into a
// SINGLE pending intent that commits the file's final state once, whenever
// `wipnote commit-queue flush` next drains.
//
// Under "none" nothing is committed or queued (bug-37c5cac2). Under the
// legacy "separate" policy the write is committed directly, matching
// how work-item artifacts behave under that same opt-in.
func persistClaimLedgerWrite(wipnoteDir, relPath, action string) {
	persistLedgerWrite(wipnoteDir, relPath, "wipnote: record claim "+action, "claim", "claim ledger commit")
}

// claimLedgerStore returns the store for the project containing wipnoteDir.
func claimLedgerStore(wipnoteDir string) *claimledger.Store {
	return claimledger.NewStore(wipnoteDir)
}

// rootSessionFor resolves the ROOT session that owns sessionID — the shard key.
//
// Sharding by root rather than by agent keeps the file count to one per session
// instead of one per agent, and intra-session contention is handled by the write
// guard. Under Claude Code subagents already share the root's session ID, so the
// lookup is usually a no-op; it matters for harnesses that spawn subagents into
// their own sessions, where agent_lineage_trace carries the link.
//
// Falls back to sessionID whenever the lineage row is absent — a shard keyed by
// a session that turns out to be a child is still correct and still queryable,
// just slightly more granular than intended.
func rootSessionFor(database *sql.DB, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	if database == nil {
		return sessionID
	}
	var root string
	err := database.QueryRow(
		`SELECT COALESCE(root_session_id, '') FROM agent_lineage_trace
		 WHERE session_id = ? AND root_session_id != '' LIMIT 1`, sessionID,
	).Scan(&root)
	if err != nil || root == "" {
		return sessionID
	}
	return root
}

// recordClaimEpisodeOpen records the start of a claim episode when a work item
// is started. It is deliberately non-fatal: the claim ledger is observability,
// and a work item must never fail to start because history could not be written.
func recordClaimEpisodeOpen(database *sql.DB, wipnoteDir, sessionID, agentID, workItemID string, startedAt time.Time) bool {
	store := claimLedgerStore(wipnoteDir)
	return recordOpen(database, store, sessionID, agentID, workItemID, startedAt, store.Open)
}

func recordOpen(database *sql.DB, store *claimledger.Store, sessionID, agentID, workItemID string, startedAt time.Time, open claimledger.OpenFunc, sharing ...claimledger.Sharing) bool {
	if sessionID == "" || workItemID == "" {
		return false
	}
	root := rootSessionFor(database, sessionID)
	reportRefusedClaims(store)
	if len(sharing) > 0 && sharing[0].TakeoverDead {
		sharing[0].OnTakeover = func(owner string) { fmt.Fprintf(stderr, "Took over %s from ended session %s.\n", workItemID, owner) }
	}
	if _, _, err := open(root, claimledger.Episode{
		WorkItemID:    workItemID,
		SessionID:     sessionID,
		RootSessionID: root,
		AgentID:       dbpkg.NormaliseAgentID(agentID),
		StartedAt:     startedAt.UTC(),
	}, sharing...); err != nil {
		rows, readErr := store.ReadShard(root)
		current := "unknown"
		if readErr == nil {
			current = dbpkg.CurrentClaim(rows, sessionID, agentID).WorkItemID
			if current == "" {
				current = "none"
			}
		}
		fmt.Fprintf(os.Stderr, "Warning: cannot record claim for %s. Current item: %s. %v\n", workItemID, current, err)
		return false
	}
	return true
}

// reportRefusedClaims tells a container worker, before it writes its next
// claim, which of its proposals the host refused. The write replaces them.
func reportRefusedClaims(store *claimledger.Store) {
	for _, r := range store.Refused() {
		fmt.Fprintf(stderr, "Warning: the host refused this worker's claim change on %s: %s.\n", r.Item, r.Reason)
	}
}

// claimEpisodeOnStart returns the hook col.Start runs inside the item lock to
// record the start's claim episode, so the record is ordered with the status
// transition itself (issue #199).
//
// Open is idempotent: it keeps an already-open episode for the same session,
// agent and item. That is right for a renewal of an item that stayed in
// progress, but not for a restart: an episode still open from before the item
// left in-progress (a completion whose sweep has not run yet, or a reset)
// carries the old StartedAt, so the completion sweep — bounded by the
// completion's UpdatedAt — would end the restarted claim and leave an
// in-progress item with no live claim. A restart therefore ends that stale
// episode and opens a fresh one stamped with this transition's UpdatedAt,
// which Start makes strictly later than the completion's.
func (t *statusTransition) claimEpisodeOnStart(open claimledger.OpenFunc) workitem.LockedHook {
	return func(prev models.NodeStatus, node *models.Node) {
		var outcome claimledger.Outcome
		if prev != models.StatusInProgress {
			outcome = claimledger.OutcomeReleased
			if prev == models.StatusDone {
				outcome = claimledger.OutcomeCompleted
			}
		}
		family, _ := delegationFamily(t.dir, t.sessionID, os.Getenv(delegateRunEnv))
		t.claimRecorded = recordOpen(nil, claimLedgerStore(t.dir), t.sessionID, t.agentID, t.id, node.UpdatedAt, open, claimledger.Sharing{Delegates: family, Forced: wiForceStart, Restart: outcome, TakeoverDead: true})
	}
}

// recordClaimEpisodeClose records the end of a claim episode. A missing open
// episode is not an error — it just means the episode was already closed (a
// repeated complete, or a reconcile that got there first).
func recordClaimEpisodeClose(database *sql.DB, wipnoteDir, sessionID, agentID, workItemID string, outcome claimledger.Outcome) {
	if sessionID == "" || workItemID == "" {
		return
	}
	root := rootSessionFor(database, sessionID)
	store := claimLedgerStore(wipnoteDir)
	_, err := store.Close(root, sessionID, dbpkg.NormaliseAgentID(agentID), workItemID, outcome, time.Now().UTC())
	if err != nil && !errors.Is(err, claimledger.ErrNoOpenEpisode) {
		claimLedgerWarn("record claim end for %s: %v", workItemID, err)
	}
}

// sweepClaimsOnCompletion closes episodes the caller's exact-match close could
// not see (another session or agent, or completion with no session id). It must
// run only once the completion has stuck: the transactional and deferred commit
// paths reopen the item on failure, and sweeping before that would end another
// holder's claim on an item that is back in progress. Only episodes that began
// no later than transitionStartedAt are closed: a session that starts the item
// after the transition holds a new claim, not a stale one.
func sweepClaimsOnCompletion(wipnoteDir, workItemID, status string, transitionStartedAt time.Time) {
	if status != "done" {
		return
	}
	recordWorkItemClaimsClosed(wipnoteDir, workItemID, claimledger.OutcomeCompleted, transitionStartedAt)
}

// recordWorkItemClaimsClosed closes any episode still open on workItemID after
// the caller's own episode was closed. Completion belongs to the item, so a
// claim left by another session, another agent id, or no session at all must
// not outlive it. Non-fatal for the same reason as the other ledger writers.
func recordWorkItemClaimsClosed(wipnoteDir, workItemID string, outcome claimledger.Outcome, startedBy time.Time) {
	if workItemID == "" {
		return
	}
	store := claimLedgerStore(wipnoteDir)
	reportRefusedClaims(store)
	if _, err := store.CloseWorkItem(workItemID, outcome, time.Now().UTC(), startedBy); err != nil {
		claimLedgerWarn("close remaining claims for %s: %v", workItemID, err)
	}
}

// claimLedgerWarn reports a ledger failure without polluting stdout or breaking
// hooks (Claude Code treats any hook stderr as an error), so it is gated behind
// WIPNOTE_DEBUG like the other best-effort artifact paths.
func claimLedgerWarn(format string, args ...any) {
	if os.Getenv("WIPNOTE_DEBUG") != "1" {
		return
	}
	fmt.Fprintf(stderr, "claim ledger: "+format+"\n", args...)
}

// claimLedgerLivePredicate reports whether a root session is still running,
// using the sessions-ledger rule shared with liveForeignClaims: a root session
// is live until it has an EndedAt. The claims-table heartbeat cannot be used
// here: ledger-projected claims carry a 1970 heartbeat, so a heartbeat
// predicate would call every live session dead. A session missing from the
// sessions ledger, or an unreadable ledger, counts as live — closing or
// archiving a running session would corrupt a real interval.
func claimLedgerLivePredicate(wipnoteDir string) claimledger.LivePredicate {
	notEnded := sessionsLedgerNotEnded(wipnoteDir)
	current := hooks.EnvSessionID("")
	return func(rootSessionID string) bool {
		// No identity to check, or the session doing the reconciling: live.
		if rootSessionID == "" || (current != "" && rootSessionID == current) {
			return true
		}
		return notEnded(rootSessionID)
	}
}

// sessionsLedgerNotEnded is the sessions-ledger liveness rule: a session is
// live until the ledger records its end. A session missing from the ledger,
// or an unreadable ledger, counts as live. `wipnote who` and claim
// reconcile/archive share it.
func sessionsLedgerNotEnded(wipnoteDir string) func(sessionID string) bool {
	recs, err := sessionledger.NewStore(wipnoteDir).ReadAll()
	if err != nil {
		return func(string) bool { return true }
	}
	ended := make(map[string]bool, len(recs))
	for _, r := range recs {
		ended[r.SessionID] = !r.IsOpen()
	}
	return func(sessionID string) bool { return !ended[sessionID] }
}

// liveForeignClaims returns the open claim episodes on workItemID held by a
// session other than callerSessionID whose root session is still running
// (bug-ec1ff126). It reads the canonical claim ledger and sessions ledger
// directly rather than the derived projection, so `feature start` pays no
// hydrate and the answer cannot be stale.
//
// LIVENESS RULE: an episode is live while its root session has no EndedAt in
// the sessions ledger. The ledger carries no heartbeat, so a session that
// crashed without recording its end stays live until reconcile closes it; the
// refusal message points at --force for that case. A root session missing
// from the sessions ledger is treated as live, the conservative choice shared
// with claimLedgerLivePredicate: refusing costs a --force, while letting two
// live sessions both claim the item silently splits its attribution.
//
// FAMILY RULE (plan-28b4a7f6 slice 16): the caller's own session or root,
// and its delegate family from the delegations ledger (delegationFamily), are
// not foreign. The delegations ledger is read only when there is a candidate.
//
// ok is false when any ledger could not be read. Callers must treat that as
// "cannot verify" and fail open, per arch:unhydrated-table-guards-fail-open.
func liveForeignClaims(wipnoteDir, workItemID, callerSessionID string) (live []claimledger.Episode, ok bool) {
	candidates, ok := openForeignEpisodes(wipnoteDir, workItemID, callerSessionID)
	if !ok || len(candidates) == 0 {
		return nil, ok
	}
	family, ok := delegationFamily(wipnoteDir, callerSessionID, os.Getenv(delegateRunEnv))
	if !ok {
		return nil, false
	}
	sessions, err := sessionledger.NewStore(wipnoteDir).ReadAll()
	if err != nil {
		return nil, false
	}
	ended := make(map[string]bool, len(sessions))
	for _, r := range sessions {
		ended[r.SessionID] = !r.IsOpen()
	}
	for _, e := range candidates {
		if family[e.SessionID] || family[e.RootSessionID] {
			continue // a co-claim within one delegation, not a collision
		}
		root := e.RootSessionID
		if root == "" {
			root = e.SessionID
		}
		if !ended[root] {
			live = append(live, e)
		}
	}
	return live, true
}

// openForeignEpisodes returns the open episodes on workItemID not held by the
// caller's own session or root. ok is false when the claim ledger cannot be
// read.
func openForeignEpisodes(wipnoteDir, workItemID, callerSessionID string) ([]claimledger.Episode, bool) {
	episodes, err := claimledger.NewStore(wipnoteDir).ReadActiveShards()
	if err != nil {
		return nil, false
	}
	return claimledger.Foreign(episodes, workItemID, callerSessionID), true
}

// checkLiveCollisionGate refuses to start workItemID while another live
// session holds it (feat-5a9839fb). --force bypasses the gate; an unreadable
// ledger fails open.
func checkLiveCollisionGate(wipnoteDir, workItemID, callerSessionID string) error {
	live, ok := liveForeignClaims(wipnoteDir, workItemID, callerSessionID)
	if !ok || len(live) == 0 {
		return nil
	}
	lines := make([]string, 0, len(live))
	for _, e := range live {
		lines = append(lines, fmt.Sprintf(
			"%s is actively claimed by session %s (agent %s, since %s).\n"+
				"Coordinate, or re-run with --force to claim anyway (e.g. if that session crashed).",
			workItemID, e.SessionID, e.AgentID, e.StartedAt.UTC().Format(time.RFC3339),
		))
	}
	return errors.New(strings.Join(lines, "\n"))
}
