package sessionalias

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/slug"
)

// Context is what is known about a session when it is named.
type Context struct {
	WorkItem, Title, Topic, Role, Track, Family string
	// Better lets a new topic replace an earlier one, as a transcript title
	// replaces the first prompt. A work item always beats a topic.
	Better bool
	// SourceAt is when a transcript title was current; zero when unknown.
	SourceAt time.Time
	// SourceLen is how many bytes of the transcript were read.
	SourceLen int64
	// GoneItem is a work item known to be deleted. A name taken from it no
	// longer stands in the way of a topic.
	GoneItem string
}

// Item is one session to name. Read is called when the name is decided, under
// the lock when writing, so a context gone stale is never stored.
type Item struct {
	SessionID string
	Read      func() Context
}

// What an automatic naming does, or would do, to a session's record.
const (
	StatusNew       = "new"
	StatusChange    = "change"
	StatusUnchanged = "unchanged"
	StatusLocked    = "locked"
	StatusUnknown   = "unknown"
)

// Proposal is the outcome for one session. For a locked record Alias is the
// name the context would give and Current the name it keeps.
type Proposal struct {
	SessionID, Status, Alias, Current string
	// Collision is true when another session forced a longer suffix.
	Collision bool
}

// Assign names one session automatically and stores the result.
func (s *Store) Assign(sessionID string, read func() Context) (Proposal, error) {
	s = s.begin()
	// Most prompts change nothing; settle those from one file, with no lock.
	cur, found, err := s.Get(sessionID)
	if err != nil {
		return Proposal{}, err
	}
	if p, _, write := propose(sessionID, read(), cur, found, nil); !write {
		return p, s.tightenRecord(sessionID, found)
	}
	out, err := s.Organize([]Item{{SessionID: sessionID, Read: read}}, true)
	if err != nil {
		return Proposal{}, err
	}
	return out[0], nil
}

// Organize names each item in order, so that no two sessions share a name.
// With apply false it writes nothing.
func (s *Store) Organize(items []Item, apply bool) ([]Proposal, error) {
	if apply {
		// One lock over all names, so two writers cannot pick the same one.
		release, err := s.lockNames()
		if err != nil {
			return nil, err
		}
		defer release()
	}
	records, held, _, err := s.load() // an unreadable record stops no other session
	if err != nil {
		return nil, err
	}
	out := make([]Proposal, 0, len(items))
	for _, it := range items {
		cur, found := records[it.SessionID]
		taken := func(n string) bool { return held.taken(n, it.SessionID) }
		p, next, write := propose(it.SessionID, it.Read(), cur, found, taken)
		if write {
			if apply {
				stored, err := s.Write(it.SessionID, next)
				if err != nil {
					return out, err
				}
				next = stored
			}
			held.drop(cur.Alias, it.SessionID)
			held.add(next.Alias, it.SessionID)
			records[it.SessionID] = next
		}
		out = append(out, p)
	}
	return out, nil
}

// holders is every session that has each name. A person may give one name to
// two sessions, so a name is free only when the last of them drops it.
type holders map[string]map[string]bool

func (h holders) add(name, id string) {
	if h[name] == nil {
		h[name] = map[string]bool{}
	}
	h[name][id] = true
}

func (h holders) drop(name, id string) { delete(h[name], id) }

// taken reports whether a session other than id has name.
func (h holders) taken(name, id string) bool {
	return len(h[name]) > 1 || (len(h[name]) == 1 && !h[name][id])
}

// lockNames takes the lock over all names of the store.
func (s *Store) lockNames() (func(), error) {
	if _, err := s.path("names"); err != nil {
		return nil, err
	}
	return s.lock(filepath.Join(s.dir, "names"))
}

// load reads every record and who holds each name. It skips a record it cannot
// read and returns why in unread.
func (s *Store) load() (records map[string]Record, held holders, unread []error, err error) {
	records, held = map[string]Record{}, holders{}
	if _, err := s.path("names"); err != nil {
		return nil, nil, nil, err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		r, found, err := s.Get(id)
		if err != nil {
			unread = append(unread, err)
		} else if found {
			records[id] = r
			held.add(r.Alias, id)
		}
	}
	return records, held, unread, nil
}

// propose decides what an automatic naming of one session does. It reads
// nothing and writes nothing; write reports whether next needs storing.
func propose(sessionID string, ctx Context, cur Record, found bool, taken func(string) bool) (p Proposal, next Record, write bool) {
	p = Proposal{SessionID: sessionID, Status: StatusUnchanged, Alias: cur.Alias, Current: cur.Alias}
	gone := !cur.Locked && ctx.GoneItem != "" && cur.WorkItem == ctx.GoneItem
	if gone { // stored even when nothing better names the session yet
		cur.WorkItem, cur.Track, cur.Source, cur.Stale = "", "", SourceAuto, true
	}
	if found && !cur.Locked && (keepsCurrent(ctx, cur) || (ctx.WorkItem == "" && !cur.Stale && olderSource(ctx, cur))) {
		return p, cur, gone
	}
	title, role := ctx.Title, cmp.Or(ctx.Role, cur.Worker)
	shown := slug.ChosenName(role, ctx.WorkItem, title)
	names := candidates(title, ctx.Topic, shown, sessionID)
	if len(names) == 0 {
		switch {
		case !found:
			p.Status = StatusUnknown
		case cur.Locked:
			p.Status = StatusLocked
		}
		return p, cur, gone
	}
	alias := cur.Alias
	// A name that already fits stays, so a freed shorter suffix renames nothing.
	if !slices.Contains(names, alias) || (taken != nil && taken(alias)) {
		alias = Name(title, ctx.Topic, shown, sessionID, taken)
	}
	if alias == "" { // every suffix this id allows is taken
		p.Status = StatusUnknown
		return p, cur, false
	}
	if cur.Locked {
		p.Status, p.Alias = StatusLocked, alias
		return p, cur, false
	}
	next = nextRecord(sessionID, alias, role, ctx, cur)
	p.Alias, p.Collision = alias, alias != names[0]
	if found && next == withSource(cur, SourceAuto) {
		return p, cur, false
	}
	p.Status = StatusChange
	if !found {
		p.Status = StatusNew
	}
	return p, next, true
}

// nextRecord is cur renamed, with what ctx knows filled in.
func nextRecord(sessionID, alias, role string, ctx Context, cur Record) Record {
	next := cur
	next.SessionID, next.Alias, next.Source, next.Locked = sessionID, alias, SourceAuto, false
	next.Stale = false
	next.Worker, next.Family = role, cmp.Or(ctx.Family, cur.Family)
	if ctx.WorkItem != "" { // the track belongs to the item, even when it has none
		next.WorkItem, next.Track = ctx.WorkItem, ctx.Track
	}
	if !ctx.SourceAt.IsZero() && !olderSource(ctx, cur) {
		next.SourceAt, next.SourceLen = ctx.SourceAt.UTC(), ctx.SourceLen
	}
	return next
}

// keepsCurrent reports that ctx knows less than what named cur: a topic never
// replaces a work item's name. Only a better topic replaces a topic, unless
// that name is stale.
func keepsCurrent(ctx Context, cur Record) bool {
	if ctx.WorkItem != "" {
		return ctx.Title == ""
	}
	return cur.WorkItem != "" || !(ctx.Better || cur.Stale)
}

// olderSource reports that ctx comes from an earlier state of the transcript
// than the one cur holds. With no time in ctx it cannot tell, and says no.
func olderSource(ctx Context, cur Record) bool {
	if ctx.SourceAt.IsZero() {
		return false
	}
	age := ctx.SourceAt.Compare(cur.SourceAt)
	return age < 0 || (age == 0 && ctx.SourceLen < cur.SourceLen)
}

// withSource lets an unlocked manual name compare equal to the same automatic
// one, so unlocking alone never rewrites a record.
func withSource(r Record, source string) Record {
	r.Source = source
	return r
}
