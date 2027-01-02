package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

// A fresh start continues the old session's work, so the new session takes
// over its work item claim with its handoff. Without the claim the write guard
// blocks the new session, and `feature start` there is refused while the old
// session still runs.

// freshStartWindow is how long before its /clear a session may have asked for
// a fresh start. The button runs /clear at once, or leaves it in the prompt for
// one Enter. A /clear long after that is a new decision, often for other work.
const freshStartWindow = 10 * time.Minute

// errHandoffTaken means another session consumed the handoff first.
var errHandoffTaken = errors.New("handoff already taken")

// consumeOnce marks rec consumed by sessionID. The check and the mark happen
// under one lock, so of two launches that race for a handoff one gets nil and
// the other errHandoffTaken.
func consumeOnce(projectDir, sessionID string, rec handoffRecord, now time.Time) error {
	release := filelock.Guard(handoffsLog(projectDir))
	defer release()
	if _, consumed := readHandoffLog(projectDir); !consumed[rec.Session].Before(rec.Time) {
		return errHandoffTaken
	}
	return appendHandoffRecord(projectDir, handoffRecord{Time: now.UTC(), Session: rec.Session, Path: rec.Path, Consumed: sessionID})
}

// claimHandover is the set of claims sessionID takes over from source, oldest
// first. The zero value moves nothing.
type claimHandover struct {
	projectDir, source, sessionID string
	rootAgent                     string
	ended                         time.Time // when source ended; zero while it runs
	store                         *claimledger.Store
	claims                        []claimledger.Episode
}

// planClaimHandover finds the claims that move with rec. sessionID must have
// consumed rec. named is true when the launcher named the source session. Then
// its open claims move. After a /clear they move only when the source asked
// for a fresh start, and SessionEnd may have closed them already.
func planClaimHandover(projectDir, sessionID string, rec handoffRecord, named bool) claimHandover {
	h := claimHandover{projectDir: projectDir, source: rec.Session, sessionID: sessionID}
	if !canTakeClaims() {
		return h // a delegate worker holds the claim its caller gave it
	}
	if !named {
		note, ok := ReadSessionEndNote(projectDir, rec.Session)
		if h.ended = note.EndTime(); !ok || !rec.Fresh || h.ended.Sub(rec.Time) > freshStartWindow {
			return h
		}
	}
	h.rootAgent = sessionRootAgent(projectDir, h.source)
	return h.collect()
}

func canTakeClaims() bool {
	return os.Getenv(DelegateRunEnv) == "" && !containerwrite.Active()
}

// A resume opens new episodes without announcing a handoff.
func resumeClaims(projectDir, sessionID string) {
	if !canTakeClaims() {
		return
	}
	note, ok := ReadSessionEndNote(projectDir, sessionID)
	if !ok || note.Reason == "clear" || note.EndTime().IsZero() {
		return
	}
	h := claimHandover{projectDir: projectDir, source: sessionID, sessionID: sessionID, ended: note.EndTime(),
		rootAgent: sessionRootAgent(projectDir, sessionID), store: claimledger.NewStore(filepath.Join(projectDir, ".wipnote"))}
	rows, err := h.store.Abandoned(sessionID, h.ended)
	if err != nil {
		LogError("resume-claim", sessionID, err.Error())
		return
	}
	for _, e := range rows {
		if h.rootClaim(e) && h.inProgress(e.WorkItemID) {
			h.claims = append(h.claims, e)
		}
	}
	h.moveClaims()
}

func (h claimHandover) collect() claimHandover {
	h.store = claimledger.NewStore(filepath.Join(h.projectDir, ".wipnote"))
	all, err := h.store.ReadAll()
	if err != nil {
		LogError("handoff-claim", h.sessionID, fmt.Sprintf("read claims: %v", err))
		return h
	}
	for _, e := range all {
		if h.heldBySource(e) && h.inProgress(e.WorkItemID) && !h.heldElsewhere(e.WorkItemID, all) {
			h.claims = append(h.claims, e)
		}
	}
	return h
}

func (h claimHandover) rootClaim(e claimledger.Episode) bool {
	return e.AgentID == db.AgentRootSentinel || e.AgentID == h.rootAgent
}

// heldBySource reports whether e is a claim the source itself holds as root
// agent, or held until its SessionEnd closed it.
func (h claimHandover) heldBySource(e claimledger.Episode) bool {
	if e.SessionID != h.source || !h.rootClaim(e) {
		return false
	}
	if e.IsOpen() {
		return true
	}
	return !h.ended.IsZero() && e.Outcome == claimledger.OutcomeAbandoned && e.EndedAt.Equal(h.ended)
}

func (h claimHandover) inProgress(item string) bool {
	node := canonicalWorkItemNode(h.projectDir, item)
	return node != nil && node.Status == models.StatusInProgress
}

// heldElsewhere reports whether an unrelated live session holds item. It
// applies the rule of the `feature start` collision gate: an open claim counts
// until the sessions ledger records the end of its root session. A claim of
// the source's own live delegate worker does not count, since the two already
// share the item. A ledger that cannot be read leaves the claim counting: a
// claim not taken costs one command, one taken twice splits the attribution.
func (h claimHandover) heldElsewhere(item string, all []claimledger.Episode) bool {
	wipnoteDir := filepath.Join(h.projectDir, ".wipnote")
	var workers map[string]bool
	for _, e := range claimledger.Foreign(all, item, h.source) {
		if e.SessionID == h.sessionID {
			continue
		}
		if workers == nil { // read only when another session holds the item
			open, _ := delegationledger.NewStore(wipnoteDir).ReadOpen()
			workers = open.WorkersOf(h.source)
		}
		root := e.RootSessionID
		if root == "" {
			root = e.SessionID
		}
		if workers[e.SessionID] || workers[root] {
			continue
		}
		rec, found, err := sessionledger.NewStore(wipnoteDir).Get(root)
		if err != nil || !found || rec.IsOpen() {
			return true
		}
	}
	return false
}

// activeItem is the item the new session works on: the newest claim.
func (h claimHandover) activeItem() string {
	if len(h.claims) == 0 {
		return ""
	}
	return h.claims[len(h.claims)-1].WorkItemID
}

// move takes over the source's workers, then closes each claim of the source
// and opens it for the new session, and returns the sentence that says so, or
// "". It goes from newest to oldest and stops at the first failure, so a claim
// given back is still the source's newest. The new start times keep the order
// of the old ones, because the newest open claim is the active item.
func (h claimHandover) move() string {
	if h.store == nil {
		return "" // nothing was due to move
	}
	h.adoptWorkers()
	moved := h.moveClaims()
	if len(moved) == 0 {
		return ""
	}
	claimAnnouncedItem(h.projectDir, h.sessionID, moved[0])
	return handoverSentence(h.source, moved)
}

func (h claimHandover) moveClaims() []string {
	if len(h.claims) == 0 {
		return nil
	}
	ids := make([]string, len(h.claims))
	for i, e := range h.claims {
		ids[i] = e.WorkItemID
	}
	var moved []string
	err := h.store.WithItems(ids, func(open claimledger.OpenFunc) error {
		rows, err := h.store.ReadActiveShards()
		if err != nil {
			return err
		}
		held := claimledger.OpenOwners(rows)
		base := time.Now().UTC()
		for i := len(h.claims) - 1; i >= 0; i-- {
			e := h.claims[i]
			if h.source == h.sessionID {
				// Resume only fills a vacancy. A handoff can transfer related or stale claims.
				if held[e.WorkItemID] != "" {
					continue
				}
			} else if h.heldElsewhere(e.WorkItemID, rows) {
				continue
			}
			took, err := h.moveOne(e, base.Add(time.Duration(i)), open)
			if err != nil {
				return fmt.Errorf("take %s from %s: %w", e.WorkItemID, h.source, err)
			}
			if took {
				held[e.WorkItemID] = h.sessionID
				moved = append(moved, e.WorkItemID)
			}
		}
		return nil
	})
	if err != nil {
		LogError("handoff-claim", h.sessionID, err.Error())
	}
	return moved
}

// adoptWorkers makes the new session a caller of the source's open runs, so
// the source's workers and the new session are family at the `feature start`
// gate. It runs before the claims move, so a worker never meets a claim of a
// stranger, and also when no claim moves: the workers still change hands.
func (h claimHandover) adoptWorkers() {
	if err := delegationledger.NewStore(filepath.Join(h.projectDir, ".wipnote")).AddCaller(h.source, h.sessionID); err != nil {
		LogError("handoff-claim", h.sessionID, fmt.Sprintf("take the workers of %s: %v", h.source, err))
	}
}

// moveOne moves one claim and reports whether the new session now holds it.
func (h claimHandover) moveOne(e claimledger.Episode, startedAt time.Time, open claimledger.OpenFunc) (bool, error) {
	root := e.RootSessionID
	if root == "" {
		root = e.SessionID
	}
	closed := false
	if e.IsOpen() {
		_, err := h.store.Close(root, e.SessionID, e.AgentID, e.WorkItemID, claimledger.OutcomeReleased, time.Time{})
		switch {
		case err == nil:
			closed = true
		case !errors.Is(err, claimledger.ErrNoOpenEpisode):
			return false, err
		case h.ended.IsZero():
			return false, nil // the source released or completed it just now
		}
		// Else the source's own SessionEnd closed it just now, as abandoned.
	}
	next := claimledger.Episode{WorkItemID: e.WorkItemID, SessionID: h.sessionID, AgentID: db.AgentRootSentinel, StartedAt: startedAt}
	if h.sessionID == h.source {
		next.AgentID = e.AgentID
	}
	_, _, err := open(h.sessionID, next)
	if err != nil {
		if closed {
			_, _, back := open(root, claimledger.Episode{WorkItemID: e.WorkItemID, SessionID: e.SessionID, RootSessionID: root, AgentID: e.AgentID})
			err = errors.Join(err, back)
		}
		return false, err
	}
	if h.inProgress(e.WorkItemID) {
		return true, nil
	}
	// Completed while the claim moved: the completion closes only claims that
	// began before it, so this one would stay open on a finished item.
	_, err = h.store.Close(h.sessionID, h.sessionID, next.AgentID, e.WorkItemID, claimledger.OutcomeCompleted, time.Time{})
	return false, err
}

// handoverSentence tells the new session what it holds. items is newest first.
func handoverSentence(source string, items []string) string {
	if len(items) > 1 {
		return fmt.Sprintf("This session now holds the claims on %s (the active one), %s, taken from session %s, which must run `wipnote <kind> start <id> --force` to take one back.",
			items[0], strings.Join(items[1:], ", "), source)
	}
	prefix, _, _ := strings.Cut(items[0], "-")
	return fmt.Sprintf("This session now holds the claim on %s, taken from session %s, which must run `wipnote %s start %s --force` to take it back.",
		items[0], source, workItemKinds[prefix].kind, items[0])
}

// claimAfterFreshStart moves the claims after a /clear when usage.handoff is
// off, so no brief is due. It consumes only a handoff a fresh start wrote.
func claimAfterFreshStart(projectDir, sessionID string, now time.Time) string {
	rec, ok := latestHandoff(projectDir, sessionID, "", true, now) // the family plays no part after a /clear
	if !ok || !rec.Fresh {
		return ""
	}
	claim, _ := consumeHandoff(projectDir, sessionID, rec, false, now)
	return claim
}
