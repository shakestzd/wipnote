package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/observe/otel/retention"
)

const refHolder = "9999ffff-0000-0000-0000-000000000009" // the session the alias names

// refStore is a store where refHolder is called alias.
func refStore(t *testing.T, alias string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".wipnote")
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionalias.NewStore(dir).Set(refHolder, alias); err != nil {
		t.Fatal(err)
	}
	return dir
}

// An ID always means its own session. Archiving the session of a like-named
// alias would remove the wrong folder.
func TestAnIDIsNeverTakenForAnAlias(t *testing.T) {
	const legacy = "sess-old"
	for name, trace := range map[string]string{
		"folder":       "sessions/" + legacy + "/events.ndjson",
		"page":         "sessions/" + legacy + ".html",
		"archive":      "archive/2026-01/" + legacy + ".tar.gz",
		"alias record": sessionalias.DirName + "/" + legacy + ".json",
	} {
		dir := refStore(t, legacy)
		path := filepath.Join(dir, filepath.FromSlash(trace))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := resolveSessionRef(dir, legacy); err != nil || got != legacy {
			t.Errorf("%s: resolved to %q, %v", name, got, err)
		}
	}
	const id = "8888ffff-0000-0000-0000-000000000008" // nothing stored
	if got, err := resolveSessionRef(refStore(t, id), id); err != nil || got != id {
		t.Errorf("shaped like an ID: resolved to %q, %v", got, err)
	}
	if got, err := resolveSessionRef(refStore(t, legacy), legacy); err != nil || got != refHolder {
		t.Errorf("a plain alias resolved to %q, %v", got, err)
	}
}

// A session with no events has little to archive. The same command again must
// still find its archive, and not take the ID for another session's alias.
func TestArchivingAnEmptySessionTwiceSparesTheAliasedOne(t *testing.T) {
	const legacy = "sess-old"
	dir := refStore(t, legacy)
	note := filepath.Join(dir, "sessions", legacy, "notes", "a.txt")
	if err := os.MkdirAll(filepath.Dir(note), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"before", "after"} {
		if got, err := resolveSessionRef(dir, legacy); err != nil || got != legacy {
			t.Errorf("%s the first archive: resolved to %q, %v", when, got, err)
		}
		if err := retention.ArchiveSession(dir, legacy, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions", legacy)); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if err := retention.ExtractArchive(dir, legacy); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(note); err != nil || string(got) != "kept" {
		t.Errorf("restored %q, %v", got, err)
	}
}

// A record that cannot be read may hold the same alias, so the one match that
// can be read is not known to be the only one.
func TestAnUnreadableRecordStopsAliasLookup(t *testing.T) {
	dir := refStore(t, "review")
	bad := filepath.Join(dir, sessionalias.DirName, "7777ffff-0000-0000-0000-000000000007.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveSessionRef(dir, "review"); err == nil {
		t.Errorf("resolved to %q", got)
	}
	if got, err := resolveSessionRef(dir, refHolder); err != nil || got != refHolder {
		t.Errorf("an ID resolved to %q, %v", got, err)
	}
}

// Some disks find 'Review' for 'review'. The active-session guard compares
// IDs, so it must get the spelling of the session that would be removed.
func TestAnIDResolvesToItsStoredSpelling(t *testing.T) {
	for typed, stored := range map[string]string{
		"review": "Review", "9999FFFF-0000-0000-0000-000000000009": refHolder,
	} {
		for _, trace := range []string{"sessions/%/events.ndjson", "sessions/%.html", "archive/2026-01/%.tar.gz", sessionalias.DirName + "/%.json"} {
			dir := filepath.Join(t.TempDir(), ".wipnote")
			path := filepath.Join(dir, filepath.FromSlash(strings.Replace(trace, "%", stored, 1)))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(strings.Replace(path, stored, typed, 1)); err != nil {
				t.Skip("this disk tells case apart")
			}
			if got, err := resolveSessionRef(dir, typed); err != nil || got != stored {
				t.Errorf("%s: %q resolved to %q, %v", trace, typed, got, err)
			}
		}
	}
}

// An alias can be set for an ID that is not there yet, in another case than the
// session that comes later. Both the alias and the ID then mean that session, in
// the spelling that the active-session guard knows.
func TestAnAliasRecordNeverHidesTheSessionsSpelling(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".wipnote")
	if _, err := sessionalias.NewStore(dir).Set("review", "cleanup"); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(dir, "sessions", "Review")
	if err := os.MkdirAll(live, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "sessions", "review")); err != nil {
		t.Skip("this disk tells case apart")
	}
	for _, ref := range []string{"cleanup", "review", "Review"} {
		if got, err := resolveSessionRef(dir, ref); err != nil || got != "Review" {
			t.Errorf("%s resolved to %q, %v", ref, got, err)
		}
	}
}

// An archive folder that cannot be searched may hold the session.
func TestAnUnreadableArchiveStopsTheLookup(t *testing.T) {
	dir := refStore(t, "review")
	if err := os.WriteFile(filepath.Join(dir, "archive"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveSessionRef(dir, "review"); err == nil {
		t.Errorf("resolved to %q", got)
	}
}
