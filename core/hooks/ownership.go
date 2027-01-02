package hooks

import (
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/sessionmove"
	"github.com/shakestzd/wipnote/core/spawnqueue"
	"github.com/shakestzd/wipnote/core/usage"
)

type ownershipSwitch struct {
	dir, to string
	rec     handoffRecord
	now     time.Time
	named   bool
	after   func(string) error
}

func sessionSwitchFor(dir, sid string) (sessionmove.Move, string) {
	var none sessionmove.Move
	if !canTakeClaims() {
		return none, ""
	}
	routes, err := sessionmove.Read(usageStoreDir(dir))
	if err != nil {
		LogError("session-switch", sid, err.Error())
		return none, ""
	}
	if next := sessionmove.Destination(routes, sid).To; next != "" {
		return none, next
	}
	for _, m := range routes {
		if m.To != sid {
			continue
		}
		_, used := readHandoffLog(dir)
		if used[m.From].Before(m.Offer) {
			return m, ""
		}
	}
	return none, ""
}

// startEffects recovers deliveries at a session start. used is the text that
// the response holds already, so a long prompt can leave room for it.
func startEffects(event *CloudEvent, dir, sid, used string) deliveryEffects {
	if event == nil || event.Harness != HarnessClaude || isSubagentEvent(event) {
		return deliveryEffects{}
	}
	return recoverDeliveries(deliveryInput{at: atStart, dir: dir, sid: sid, transcript: event.TranscriptPath, used: used,
		resume: event.Source == "resume", cleared: event.Source == "clear" || event.Source == "compact", now: time.Now()})
}

func startOrRecover(event *CloudEvent, dir, sid string, pending sessionmove.Move, res *HookResult) string {
	fx := startEffects(event, dir, sid, res.AdditionalContext)
	fx.into(res)
	if fx.settled {
		if event.Source == "clear" {
			return delegateHint(event, dir, sid)
		}
		return ""
	}
	if pending.From == "" {
		return usageSessionStart(event, dir, sid)
	}
	newest, _ := readHandoffLog(dir)
	rec := newest[pending.From]
	rec.Time, rec.Fresh = pending.Offer, !pending.Named
	claim, brief := consumeHandoff(dir, sid, rec, pending.Named, time.Now())
	if !usage.LoadConfig(dir).Handoff {
		brief = ""
	}
	return joinSessionStartContext(claim, brief)
}

func (tx ownershipSwitch) wrote(step string, err error) error {
	if err != nil || tx.after == nil {
		return err
	}
	return tx.after(step)
}

// Hold the pickup lock through the final receipt. A crash leaves the route
// in place so only its destination can finish the same offer.
func (tx ownershipSwitch) run() (string, string, error) {
	unlock, err := filelock.GuardStrict(handoffsLog(tx.dir))
	if err != nil {
		return "", "", err
	}
	defer unlock()
	rec := tx.rec
	_, used := readHandoffLog(tx.dir)
	if !used[rec.Session].Before(rec.Time) {
		return "", "", errHandoffTaken
	}
	h := prepareHandover(tx.dir, tx.to, rec, tx.named)
	var moved []string
	var body, notices string
	h.takeover = func(root string) { notices += " Took over from ended session " + root + "." }
	if h.store != nil {
		h.transfer, err = tx.reserve(used[rec.Session])
		if err != nil {
			return "", "", err
		}
		if !used[rec.Session].Before(h.transfer.Offer) {
			return tx.reoffer(h.transfer.ID)
		}
		h.after = tx.after
		h = h.collect()
		h.finish = func(items []string, validate func() error) error {
			var finishErr error
			body, finishErr = tx.finish(tx.to, items, h.transfer.ID, validate)
			return finishErr
		}
		moved, err = tx.moveOwnership(h)
		if err != nil {
			return "", "", err
		}
	} else {
		body, err = tx.finish(rec.Session, nil, "", nil)
	}
	return h.announce(moved) + h.unowned() + notices, body, err
}

func (tx ownershipSwitch) finish(reader string, moved []string, id string, validate func() error) (string, error) {
	rec := tx.rec
	if validate != nil {
		if err := validate(); err != nil {
			return "", err
		}
	}
	st := tx.assignment(reader, moved)
	if reader != rec.Session {
		st.includeHistory(usageStoreDir(tx.dir), rec.Session)
	}
	body := renderUsageHandoff(tx.dir, rec.Session, st.ID, renderResumeBrief(st), rec.Context)
	if err := tx.wrote("brief", writeSessionFile(tx.dir, rec.Session, usageHandoffFile, []byte(body))); err != nil {
		return "", err
	}
	if validate != nil {
		if err := validate(); err != nil {
			return "", err
		}
	}
	return body, tx.consume(id)
}

func (tx ownershipSwitch) assignment(reader string, moved []string) *resumeState {
	if reader == tx.rec.Session {
		return loadResumeState(tx.dir, reader, "")
	}
	item := ""
	if len(moved) > 0 {
		item = moved[0]
	}
	return readAssignment(tx.dir, reader, item)
}

// A reoffer shares the saved brief. The original successor keeps the work.
func (tx ownershipSwitch) reoffer(id string) (string, string, error) {
	path, err := sessionFilePath(tx.dir, tx.rec.Session, usageHandoffFile)
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	return "", string(data), tx.consume(id)
}

func (tx ownershipSwitch) consume(id string) error {
	return tx.wrote("consumed", appendHandoffRecord(tx.dir, handoffRecord{Event: tx.rec.Event, Time: tx.now.UTC(), Session: tx.rec.Session, Path: tx.rec.Path, Consumed: tx.to, SwitchID: id}))
}

func (tx ownershipSwitch) reserve(consumed time.Time) (sessionmove.Move, error) {
	store := usageStoreDir(tx.dir)
	routes, err := sessionmove.Read(store)
	m := routes[tx.rec.Session]
	if err != nil {
		return m, err
	}
	if m.ID != "" {
		if consumed.Before(m.Offer) && m.To != tx.to {
			return m, errHandoffTaken
		}
		return m, nil
	}
	m = sessionmove.Move{ID: uuid.NewString(), From: tx.rec.Session, To: tx.to, Offer: tx.rec.Time, At: tx.now.UTC(), Named: tx.named}
	return m, tx.wrote("intent", sessionmove.Save(store, m))
}

func (tx ownershipSwitch) moveOwnership(h claimHandover) ([]string, error) {
	m, dir := h.transfer, usageStoreDir(tx.dir)
	if h.err != nil {
		return nil, h.err
	}
	if _, err := h.store.ReadShard(m.To); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "delegate", spawnqueue.FileName)
	if err := tx.wrote("queue", spawnqueue.SwitchCaller(path, m.From, m.To, m.ID)); err != nil {
		return nil, err
	}
	if err := tx.wrote("workers", delegationledger.NewStore(dir).SwitchCaller(m)); err != nil {
		return nil, err
	}
	family, err := agent.LookupSessionFamily(tx.dir, m.From)
	if err != nil {
		return nil, err
	}
	if family == "" {
		family = m.From
	}
	if err := tx.wrote("family", agent.RegisterSessionFamilyForSwitch(tx.dir, m.To, family, m.ID)); err != nil {
		return nil, err
	}
	state, err := agent.ReadSessionState(tx.dir, m.To)
	if err != nil {
		return nil, err
	}
	var name string
	if state != nil {
		name = state.AgentID
	}
	if err := tx.wrote("state", agent.WriteSessionStateForSwitch(tx.dir, m.To, name, family, m.ID)); err != nil {
		return nil, err
	}
	return h.moveClaims()
}

func (st *resumeState) includeHistory(dir, source string) {
	old := &resumeState{}
	resumeReader{dir, source, old}.history()
	seen := map[string]bool{st.ID: true}
	for _, it := range st.History {
		seen[it.ID] = true
	}
	for _, it := range old.History {
		if !seen[it.ID] {
			st.History = append(st.History, it)
		}
	}
	st.Diagnostics = append(st.Diagnostics, old.Diagnostics...)
}
