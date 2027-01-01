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
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/sessionmove"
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

// claimHandover is the set of claims sessionID takes over from source, oldest
// first. The zero value moves nothing.
type claimHandover struct {
	projectDir, source, sessionID string
	rootAgent                     string
	transfer                      sessionmove.Move
	after                         func(string) error
	err                           error
	ended                         time.Time // when source ended; zero while it runs
	store                         *claimledger.Store
	claims                        []claimledger.Episode
}

// A named launch takes open claims. A clear requires a recent fresh start.
func prepareHandover(projectDir, sessionID string, rec handoffRecord, named bool) claimHandover {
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
	h.store = claimledger.NewStore(usageStoreDir(projectDir))
	return h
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
		if h.heldBySource(e) && h.inProgress(e.WorkItemID) {
			h.claims = append(h.claims, e)
		}
	}
	if _, err := h.moveClaims(); err != nil {
		LogError("resume-claim", sessionID, err.Error())
	}
}

func (h claimHandover) collect() claimHandover {
	all, err := h.store.ReadAll()
	if err != nil {
		h.err = err
		return h
	}
	sharing := h.sharing()
	for _, e := range all {
		if h.heldBySource(e) && h.inProgress(e.WorkItemID) && h.store.Available(all, e.WorkItemID, h.sessionID, sharing) {
			h.claims = append(h.claims, e)
		}
	}
	return h
}

// heldBySource reports whether e is a claim the source itself holds as root
// agent, or held until its SessionEnd closed it.
func (h claimHandover) heldBySource(e claimledger.Episode) bool {
	if e.SessionID != h.source || (e.AgentID != db.AgentRootSentinel && e.AgentID != h.rootAgent) {
		return false
	}
	if h.transfer.ID != "" && e.SwitchID == h.transfer.ID && e.Outcome == claimledger.OutcomeReleased {
		return true
	}
	if e.IsOpen() {
		return h.sessionID != h.source
	}
	return h.abandonedDuringMove(e)
}

func (h claimHandover) abandonedDuringMove(e claimledger.Episode) bool {
	if e.Outcome != claimledger.OutcomeAbandoned {
		return false
	}
	if h.transfer.Named {
		return !e.EndedAt.Before(h.transfer.At)
	}
	return !h.ended.IsZero() && e.EndedAt.Equal(h.ended)
}

func (h claimHandover) inProgress(item string) bool {
	node := canonicalWorkItemNode(h.projectDir, item)
	return node != nil && node.Status == models.StatusInProgress
}

func (h claimHandover) sharing() claimledger.Sharing {
	if h.source == h.sessionID {
		return claimledger.Sharing{Restore: true}
	}
	open, _ := delegationledger.NewStore(filepath.Join(h.projectDir, ".wipnote")).ReadOpen()
	workers := open.WorkersOf(h.source)
	for id := range open.WorkersOf(h.sessionID) {
		workers[id] = true
	}
	return claimledger.Sharing{Family: h.source, Delegates: workers}
}

func (h claimHandover) announce(moved []string) string {
	if len(moved) == 0 {
		return ""
	}
	claimAnnouncedItem(h.projectDir, h.sessionID, moved[0])
	return handoverSentence(h.source, moved)
}

func (h claimHandover) moveClaims() ([]string, error) {
	if h.err != nil {
		return nil, h.err
	}
	if len(h.claims) == 0 {
		return nil, nil
	}
	ids := make([]string, len(h.claims))
	for i, e := range h.claims {
		ids[i] = e.WorkItemID
	}
	var moved []string
	err := h.store.WithItems(ids, func(open claimledger.OpenFunc) error {
		sharing := h.sharing()
		base := h.transfer.At
		if base.IsZero() {
			base = time.Now().UTC()
		}
		for i := len(h.claims) - 1; i >= 0; i-- {
			e := h.claims[i]
			took, err := h.moveOne(e, base.Add(time.Duration(i)), open, sharing)
			if errors.Is(err, claimledger.ErrHeld) {
				continue
			}
			if err != nil {
				return fmt.Errorf("take %s from %s: %w", e.WorkItemID, h.source, err)
			}
			if took {
				moved = append(moved, e.WorkItemID)
			}
		}
		return nil
	})
	return moved, err
}

// moveOne runs under WithItems. The source release publishes the staged
// successor. A restart after staging finds the same row by switch ID.
func (h claimHandover) moveOne(e claimledger.Episode, startedAt time.Time, open claimledger.OpenFunc, sharing claimledger.Sharing) (bool, error) {
	next := claimledger.Episode{SwitchID: h.transfer.ID, WorkItemID: e.WorkItemID, SessionID: h.sessionID, AgentID: db.AgentRootSentinel, StartedAt: startedAt}
	if h.sessionID == h.source {
		next.AgentID = e.AgentID
	}
	if e.IsOpen() {
		root := e.RootSessionID
		if root == "" {
			root = e.SessionID
		}
		row, err := h.currentEpisode(root, e)
		if err != nil || row.ID == "" {
			return false, err
		}
		if row.IsOpen() {
			next.PreviousRoot, next.PreviousID = root, e.ID
		}
	}
	if _, _, err := open(h.sessionID, next, sharing); err != nil {
		return false, err
	}
	if h.after != nil {
		if err := h.after("open"); err != nil {
			return false, err
		}
	}
	if next.PreviousID != "" {
		_, err := h.store.CloseForSwitch(next.PreviousRoot, e.SessionID, e.AgentID, e.WorkItemID, claimledger.OutcomeReleased, time.Time{}, h.transfer.ID)
		if err != nil && !errors.Is(err, claimledger.ErrNoOpenEpisode) {
			return false, err
		}
		if h.after != nil {
			if err := h.after("release"); err != nil {
				return false, err
			}
		}
	}
	if h.inProgress(e.WorkItemID) {
		return true, nil
	}
	_, err := h.store.Close(h.sessionID, h.sessionID, next.AgentID, e.WorkItemID, claimledger.OutcomeCompleted, time.Time{})
	return false, err
}

// Recheck the exact episode, since SessionEnd may have won the race after selection.
func (h claimHandover) currentEpisode(root string, e claimledger.Episode) (claimledger.Episode, error) {
	rows, err := h.store.ReadShard(root)
	for _, row := range rows {
		if row.ID != e.ID {
			continue
		}
		if row.IsOpen() || row.Outcome == claimledger.OutcomeAbandoned && (h.transfer.Named || !h.ended.IsZero()) {
			return row, nil
		}
	}
	return claimledger.Episode{}, err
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
