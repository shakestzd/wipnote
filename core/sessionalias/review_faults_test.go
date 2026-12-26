package sessionalias

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/slug"
)

func hold(t *testing.T, path string) func() {
	t.Helper()
	release, err := filelock.GuardStrict(path)
	if err != nil {
		t.Fatal(err)
	}
	return release
}

func TestBoundedAssignSharesOneDeadlineAcrossLocks(t *testing.T) {
	s, dir := newStore(t)
	names := hold(t, filepath.Join(dir, DirName, "names"))
	record := hold(t, filepath.Join(dir, DirName, sidA+".json"))
	defer record()
	time.AfterFunc(150*time.Millisecond, names)
	start := time.Now()
	_, err := s.Bounded(200*time.Millisecond).Assign(sidA, fixed(Context{Topic: "a topic"}))
	if took := time.Since(start); err == nil || took > 300*time.Millisecond {
		t.Fatalf("err=%v after %s, want one 200ms deadline", err, took)
	}
}

func TestOlderTitleDoesNotOverwriteANewerOne(t *testing.T) {
	s, _ := newStore(t)
	at := func(hour int) time.Time { return time.Date(2026, 1, 1, hour, 0, 0, 0, time.UTC) }
	title := func(topic string, hour int) func() Context {
		return fixed(Context{Topic: topic, Better: true, SourceAt: at(hour)})
	}
	for _, read := range []func() Context{title("Newer title", 2), title("Older title", 1)} {
		if _, err := s.Assign(sidA, read); err != nil {
			t.Fatal(err)
		}
	}
	r, _, err := s.Get(sidA)
	if err != nil || r.Alias != "Newer title abcd" || !r.SourceAt.Equal(at(2)) {
		t.Fatalf("record = %+v err=%v", r, err)
	}
	again, err := s.Assign(sidA, title("Newer title", 2))
	if err != nil || again.Status != StatusUnchanged {
		t.Errorf("repeat: %+v err=%v", again, err)
	}
}

func TestLockedRecordWithNoContextCountsAsLocked(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Set(sidA, "mine"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Organize([]Item{{SessionID: sidA, Read: fixed(Context{})}}, false)
	if err != nil || len(got) != 1 || got[0].Status != StatusLocked || got[0].Alias != "mine" {
		t.Fatalf("proposals = %+v err=%v", got, err)
	}
}

func TestNewItemWithoutATrackClearsTheOldTrack(t *testing.T) {
	s, _ := newStore(t)
	for _, ctx := range []Context{{WorkItem: "feat-1", Title: "One", Track: "trk-1"}, {WorkItem: "feat-2", Title: "Two"}} {
		if _, err := s.Assign(sidA, fixed(ctx)); err != nil {
			t.Fatal(err)
		}
	}
	if r, _, err := s.Get(sidA); err != nil || r.WorkItem != "feat-2" || r.Track != "" {
		t.Errorf("record = %+v err=%v", r, err)
	}
}

// Automatic naming picks a name from what it loaded, so no name may change
// hands before it writes.
func TestManualNameWaitsForARunningOrganize(t *testing.T) {
	s, _ := newStore(t)
	set := make(chan error, 1)
	read := func() Context {
		go func() { _, err := s.Set(sidB, "Fix it abcd"); set <- err }()
		time.Sleep(50 * time.Millisecond)
		if r, found, _ := s.Get(sidB); found {
			t.Errorf("name %q was given out during the naming", r.Alias)
		}
		return Context{Topic: "Fix it"}
	}
	if _, err := s.Organize([]Item{{SessionID: sidA, Read: read}}, true); err != nil {
		t.Fatal(err)
	}
	if err := <-set; err != nil {
		t.Fatal(err)
	}
	if r, _, _ := s.Get(sidB); r.Alias != "Fix it abcd" || !r.Locked {
		t.Errorf("manual name lost: %+v", r)
	}
}

// A title line has no time of its own, so two reads can share the last
// message. The longer read is the newer one.
func TestShorterReadDoesNotOverwriteALongerOne(t *testing.T) {
	s, _ := newStore(t)
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	title := func(topic string, size int64) func() Context {
		return fixed(Context{Topic: topic, Better: true, SourceAt: at, SourceLen: size})
	}
	for _, step := range []struct {
		read func() Context
		want string
	}{
		{title("New", 200), "New abcd"}, {title("Old", 100), "New abcd"}, {title("Newest", 300), "Newest abcd"},
	} {
		if _, err := s.Assign(sidA, step.read); err != nil {
			t.Fatal(err)
		}
		if r, _, _ := s.Get(sidA); r.Alias != step.want {
			t.Errorf("alias = %q, want %q", r.Alias, step.want)
		}
	}
}

// A deleted item no longer holds the name, and leaves no track behind.
func TestDeletedItemGivesWayToATitle(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Assign(sidA, fixed(Context{WorkItem: "feat-1", Title: "Fix it", Track: "trk-1"})); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ gone, want string }{{"feat-2", "Fix it abcd"}, {"feat-1", "Replacement abcd"}} {
		if _, err := s.Assign(sidA, fixed(Context{Topic: "Replacement", Better: true, GoneItem: c.gone})); err != nil {
			t.Fatal(err)
		}
		if r, _, _ := s.Get(sidA); r.Alias != c.want || (r.WorkItem == "") != (c.gone == "feat-1") || (r.Track == "") != (r.WorkItem == "") {
			t.Errorf("gone %s: %+v", c.gone, r)
		}
	}
}

// The name wipnote makes from the item only repeats the title.
func TestMadeUpWorkerNameIsNotShownTwice(t *testing.T) {
	s, _ := newStore(t)
	const item, title = "feat-00112233", "Fix it"
	worker := slug.WorkerName(item, title)
	if _, err := s.Assign(sidA, fixed(Context{WorkItem: item, Title: title, Role: worker})); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := s.Get(sidA); r.Alias != "Fix it abcd" || r.Worker != worker {
		t.Errorf("record = %+v", r)
	}
}

func TestUnchangedAssignTightensTheRecord(t *testing.T) {
	skipWithoutModes(t)
	s, dir := newStore(t)
	path := filepath.Join(dir, DirName, sidA+".json")
	for range 2 {
		if _, err := s.Assign(sidA, fixed(Context{Topic: "a topic"})); err != nil {
			t.Fatal(err)
		}
		wantPrivate(t, path)
		chmod(t, path, 0o644)
		chmod(t, filepath.Dir(path), 0o755)
	}
	if _, err := s.Assign(sidA, fixed(Context{Topic: "a topic"})); err != nil {
		t.Fatal(err)
	}
	wantPrivate(t, path)
	wantPrivate(t, filepath.Dir(path))
}

// The deletion is stored at once, so the next words that say something name
// the session, even plain ones.
func TestDeletedItemIsForgottenWithoutATitle(t *testing.T) {
	s, _ := newStore(t)
	later := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, c := range []struct {
		ctx  Context
		want string
	}{
		{Context{WorkItem: "feat-1", Title: "Fix it", Track: "trk-1", SourceAt: later}, "Fix it abcd"},
		{Context{GoneItem: "feat-1"}, "Fix it abcd"},
		{Context{Topic: "tidy the docs", SourceAt: later.Add(-time.Hour)}, "tidy the docs abcd"},
		{Context{Topic: "a later prompt"}, "tidy the docs abcd"},
	} {
		if _, err := s.Assign(sidA, fixed(c.ctx)); err != nil {
			t.Fatal(err)
		}
		r, _, _ := s.Get(sidA)
		if r.Alias != c.want || r.Locked || (i > 0 && (r.WorkItem != "" || r.Track != "")) {
			t.Errorf("step %d: %+v", i, r)
		}
	}
}

// A person may give one name to two sessions. When one of them is renamed, the
// other still has it.
func TestANameIsTakenWhileAnySessionHasIt(t *testing.T) {
	const third = "abcd3333-1111-2222-3333-444455556666"
	for _, renamed := range []string{sidA, sidB} {
		s, _ := newStore(t)
		for _, id := range []string{sidA, sidB} {
			if _, err := s.Set(id, "Fix it abcd"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Unlock(renamed); err != nil {
			t.Fatal(err)
		}
		out, err := s.Organize([]Item{
			{SessionID: renamed, Read: fixed(Context{Topic: "Another job", Better: true})},
			{SessionID: third, Read: fixed(Context{Topic: "Fix it"})},
		}, true)
		if err != nil || out[1].Alias == "Fix it abcd" {
			t.Errorf("after renaming %s the name was given again: %+v, %v", renamed, out, err)
		}
	}
}
