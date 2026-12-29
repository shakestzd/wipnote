package prfollow

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"

	"github.com/shakestzd/wipnote/core/hostpath"
	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// What an Entry records.
const (
	EventAttempt   = "attempt"   // a worker was started
	EventCandidate = "candidate" // its fix passed the checks and is about to be pushed
	EventPushed    = "pushed"    // the fix is on the pull request
	EventWrong     = "wrong"     // the worker says the finding is wrong; the person decides
	EventRefused   = "refused"   // the worker added a commit that it may not add; the person decides
)

// Entry is one line of the follow's state. It is stored as a note on the work
// item, so a later follow goes on from there. It names the finding and its
// place, never what somebody wrote.
type Entry struct {
	PR    int
	Event string
	madeFor
	Path   string // empty when the finding has no place in a file
	Line   int
	Commit string // the fix of a candidate or pushed entry
}

// madeFor is all that a fix was made for, each as a note can hold it. Every entry
// names the finding, and only a candidate the rest.
type madeFor struct {
	ID, Version string // of the finding
	Head, Base  string // the head commit and the name of the base branch
}

func fixOf(pr PullRequest, f gitwatch.Finding) madeFor {
	return madeFor{ID: noteWord(f.ID), Version: noteWord(f.Version), Head: pr.Head, Base: noteWord(pr.Base)}
}

func newEntry(pr int, event string, f gitwatch.Finding) Entry {
	e := Entry{PR: pr, Event: event, madeFor: madeFor{ID: noteWord(f.ID), Version: noteWord(f.Version)}}
	if f.Path != "" {
		e.Path, e.Line = noteWord(f.Path), f.Line
	}
	return e
}

// String is the note:
// pr-follow PR 7 | pushed | <version> | <id> | <path>@<line> | <commit>,
// and for a candidate then | <head> | <base branch>.
func (e Entry) String() string {
	place, commit := "-", "-"
	if e.Path != "" {
		place = e.Path + "@" + strconv.Itoa(e.Line)
	}
	if e.Commit != "" {
		commit = e.Commit
	}
	note := fmt.Sprintf("pr-follow PR %d | %s | %s | %s | %s | %s", e.PR, e.Event, e.Version, e.ID, place, commit)
	if e.Head != "" && e.Base != "" {
		note += " | " + e.Head + " | " + e.Base
	}
	return note
}

var entryPattern = regexp.MustCompile(`^pr-follow PR ([0-9]+) \| (` + EventAttempt + `|` + EventCandidate + `|` + EventPushed + `|` + EventWrong + `|` + EventRefused +
	`) \| ([^|]+) \| ([^|]+) \| (?:-|([^|]+)@([0-9]+)) \| (?:-|([0-9a-f]{40,64}))(?: \| ([0-9a-f]{40,64})(?: \| ([^|]+))?)?$`)

// ParseEntry reads a note back. Every other note on the item is not an entry.
func ParseEntry(note string) (Entry, bool) {
	m := entryPattern.FindStringSubmatch(note)
	if m == nil {
		return Entry{}, false
	}
	e := Entry{Event: m[2], Path: m[5], Commit: m[7], madeFor: madeFor{ID: m[4], Version: m[3], Head: m[8], Base: m[9]}}
	e.PR, _ = strconv.Atoi(m[1])
	e.Line, _ = strconv.Atoi(m[6])
	return e, true
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:@#+()-]([A-Za-z0-9_./:@#+() -]{0,98}[A-Za-z0-9_./:@#+()-])?$`)

// noteWord is s when a note can hold it as it is, else a hash of it. A check's
// name or a path is somebody else's text: it may be long, or look like a
// credential or a home folder, which wipnote note refuses.
func noteWord(s string) string {
	if plainWord.MatchString(s) && !secretscan.Match([]byte(s)) && len(hostpath.Find(s)) == 0 {
		return s
	}
	return fmt.Sprintf("sha256-%x", sha256.Sum256([]byte(s)))[:27]
}
