package prfollow

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

var openPR = PullRequest{Number: 7, State: "OPEN", Branch: "fix/one", Base: "main", Default: "main", Head: "h1",
	Complete: true}

var threadFinding = gitwatch.Finding{ID: "t1", Kind: gitwatch.FindingThread, Version: "1", Title: "Off by one",
	Path: "internal/x.go", Line: 12, Author: "owner", Trusted: true, Text: "The loop skips the last row.",
	Link: "https://example.test/pull/7#r1"}

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func checkFinding(version string) gitwatch.Finding {
	return gitwatch.Finding{ID: "check:unit", Kind: gitwatch.FindingCheck, Version: version, Title: "unit", Trusted: true}
}

func times(n int, event string, f gitwatch.Finding) memory {
	m := memory{pr: 7}
	for range n {
		m.add(newEntry(7, event, f))
	}
	return m
}

func TestDecideEndsOnlyWhenNothingIsOpen(t *testing.T) {
	pending := openPR
	pending.Pending = 1
	partial := openPR
	partial.Complete = false
	cases := []struct {
		name     string
		pr       PullRequest
		findings []gitwatch.Finding
		settled  bool
		want     move
	}{
		{"all green", openPR, nil, true, moveReady},
		{"checks may still register", openPR, nil, false, moveWait},
		{"a part was not read", partial, nil, true, moveWait},
		{"a check still runs", pending, nil, true, moveWait},
		{"an untrusted finding is open", openPR, []gitwatch.Finding{{ID: "x", Version: "1"}}, true, movePerson},
		{"an untrusted finding while a check runs", pending, []gitwatch.Finding{{ID: "x", Version: "1"}}, true, moveWait},
		{"an untrusted finding before the checks register", openPR, []gitwatch.Finding{{ID: "x", Version: "1"}}, false, moveWait},
		{"a trusted finding", openPR, []gitwatch.Finding{checkFinding("h1")}, true, moveWork},
		{"a trusted finding while a check runs", pending, []gitwatch.Finding{checkFinding("h1")}, false, moveWork},
	}
	for _, c := range cases {
		if got := decide(c.pr, c.findings, memory{pr: 7}, c.settled); got.move != c.want {
			t.Errorf("%s: move %v, want %v", c.name, got.move, c.want)
		}
	}
}

// A handled version stays handled; a new version of the same thing is new.
func TestDecideSkipsHandledVersions(t *testing.T) {
	for _, event := range []string{EventPushed, EventWrong, EventRefused} {
		m := times(1, event, threadFinding)
		d := decide(openPR, []gitwatch.Finding{threadFinding}, m, true)
		if d.move != movePerson || len(d.waiting) != 1 {
			t.Errorf("%s: %+v", event, d)
		}
		next := threadFinding
		next.Version = "2"
		if d := decide(openPR, []gitwatch.Finding{next}, m, true); d.move != moveWork {
			t.Errorf("%s: a new comment must start a worker, got %+v", event, d)
		}
	}
}

// The end of a thread can take back its start, so no worker gets a part of it.
func TestDecideLeavesALongThreadToThePerson(t *testing.T) {
	for size, want := range map[int]move{maxQuoted: moveWork, maxQuoted + 1: movePerson} {
		f := threadFinding
		f.Text = strings.Repeat("é", size)
		d := decide(openPR, []gitwatch.Finding{f}, memory{pr: 7}, true)
		if d.move != want || want == movePerson && !strings.Contains(d.waiting[0], "too long") {
			t.Errorf("%d characters: %+v", size, d.waiting)
		}
	}
}

// A new head or a new comment is a new version, and not three more attempts.
func TestDecideStopsAfterThreeAttemptsInAnyVersion(t *testing.T) {
	for _, f := range []gitwatch.Finding{checkFinding("0"), threadFinding} {
		m := memory{pr: 7}
		for n := range maxAttempts {
			f.Version = strconv.Itoa(n)
			if d := decide(openPR, []gitwatch.Finding{f}, m, true); d.move != moveWork {
				t.Errorf("%s: %d attempts leave one more: %+v", f.Kind, n, d)
			}
			m.add(newEntry(7, EventAttempt, f))
		}
		f.Version = "new"
		if d := decide(openPR, []gitwatch.Finding{f}, m, true); d.move != movePerson || !strings.Contains(d.waiting[0], "3 attempts") {
			t.Errorf("%s: after three attempts: %+v", f.Kind, d)
		}
	}
}

func TestACandidateIsOpenUntilItIsPushed(t *testing.T) {
	e := newEntry(7, EventCandidate, threadFinding)
	e.Commit = shaA
	m := newMemory(7, []Entry{e})
	if m.last(threadFinding).Event != "" {
		t.Error("a candidate alone does not handle the finding")
	}
	if got := m.undelivered(); !slices.Equal(got, []Entry{e}) {
		t.Errorf("undelivered %+v", got)
	}
	e.Event = EventPushed
	m.add(e)
	if len(m.undelivered()) != 0 || m.last(threadFinding).Event != EventPushed {
		t.Error("a pushed entry closes the candidate and handles the finding")
	}
}

func TestRoundsCountTheSamePlace(t *testing.T) {
	at := func(id, path string, line int) gitwatch.Finding {
		return gitwatch.Finding{ID: id, Kind: gitwatch.FindingThread, Version: "1", Path: path, Line: line}
	}
	m := memory{pr: 7}
	for _, f := range []gitwatch.Finding{at("a", "x.go", 40), at("b", "x.go", 45), at("c", "x.go", 400), at("d", "y.go", 40)} {
		m.add(newEntry(7, EventAttempt, f))
		m.add(newEntry(7, EventPushed, f))
	}
	if n := m.rounds(at("e", "x.go", 50)); n != 2 {
		t.Errorf("near x.go:50 there were %d rounds, want 2", n)
	}
	if n := times(3, EventPushed, checkFinding("h1")).rounds(checkFinding("h4")); n != 3 {
		t.Errorf("the same check had %d rounds, want 3", n)
	}
}

func TestMemoryReadsOnlyItsOwnPullRequest(t *testing.T) {
	m := newMemory(7, []Entry{newEntry(8, EventPushed, threadFinding), newEntry(7, EventAttempt, threadFinding)})
	if m.attempts(threadFinding) != 1 || m.last(threadFinding).Event != "" {
		t.Errorf("memory %+v", m)
	}
}
