package sessionalias

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shakestzd/wipnote/core/worktree"
)

const sid = "0f0e0d0c-1111-2222-3333-444455556666"

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".wipnote")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return NewStore(dir), dir
}

func TestManualSetRoundTripsEveryField(t *testing.T) {
	s, dir := newStore(t)
	want := Record{WorkItem: "feat-1", Track: "trk-1", Family: "fam-1", Worker: "w1"}
	if _, err := s.Write(sid, Record{Alias: "auto name", Source: SourceAuto,
		WorkItem: want.WorkItem, Track: want.Track, Family: want.Family, Worker: want.Worker}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(sid, "my name"); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.Get(sid)
	if err != nil || !found {
		t.Fatalf("Get: found=%v err=%v", found, err)
	}
	if got.Alias != "my name" || got.Source != "manual" || !got.Locked || got.Revision != 2 {
		t.Errorf("record = %+v", got)
	}
	if got.WorkItem != "feat-1" || got.Track != "trk-1" || got.Family != "fam-1" || got.Worker != "w1" {
		t.Errorf("context lost: %+v", got)
	}
	if got.UpdatedAt.IsZero() {
		t.Error("updated time not set")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "session-aliases", sid+".json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"session_id": "` + sid + `"`, `"alias"`, `"source"`, `"locked"`, `"revision"`, `"updated_at"`,
		`"work_item"`, `"track"`, `"family"`, `"worker"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("file lacks %s: %s", key, raw)
		}
	}
}

func TestAutoWriteNeverChangesLockedRecord(t *testing.T) {
	s, dir := newStore(t)
	if _, err := s.Set(sid, "mine"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "session-aliases", sid+".json")
	before, _ := os.ReadFile(path)
	got, err := s.Write(sid, Record{Alias: "generated", Source: SourceAuto, WorkItem: "feat-2"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || got.Alias != "mine" || !got.Locked {
		t.Errorf("locked record changed: %s -> %s", before, after)
	}
}

func TestAutoWriteCannotLock(t *testing.T) {
	s, _ := newStore(t)
	got, err := s.Write(sid, Record{Alias: "a", Source: SourceAuto, Locked: true})
	if err != nil || got.Locked {
		t.Errorf("auto write locked=%v err=%v", got.Locked, err)
	}
}

func TestUnlockKeepsAliasAndAllowsAutoWrite(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Set(sid, "mine"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Unlock(sid)
	if err != nil {
		t.Fatal(err)
	}
	if got.Alias != "mine" || got.Locked || got.Revision != 2 {
		t.Errorf("after unlock: %+v", got)
	}
	got, err = s.Write(sid, Record{Alias: "generated", Source: SourceAuto})
	if err != nil || got.Alias != "generated" || got.Source != "auto" {
		t.Errorf("auto after unlock: %+v err=%v", got, err)
	}
}

func TestUnlockMissingRecordFails(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Unlock(sid); err == nil {
		t.Error("want error")
	}
}

func TestValidation(t *testing.T) {
	s, _ := newStore(t)
	bad := map[string]string{
		"empty": "", "spaces": "   ", "49 runes": strings.Repeat("é", 49),
		"two lines": "a\nb", "tab": "a\tb", "escape": "a\x1bb",
		"line separator": "a\u2028b", "bad utf8": "a\xffb",
	}
	for name, alias := range bad {
		if _, err := s.Set(sid, alias); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := s.Set(sid, strings.Repeat("é", 48)); err != nil {
		t.Errorf("48 runes rejected: %v", err)
	}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`, "../x"} {
		if _, err := s.Set(id, "ok"); err == nil {
			t.Errorf("session id %q accepted", id)
		}
		if _, _, err := s.Get(id); err == nil {
			t.Errorf("Get accepted session id %q", id)
		}
	}
	if _, err := s.Write(sid, Record{Alias: "x", Source: "other"}); err == nil {
		t.Error("unknown source accepted")
	}
}

// snapshot maps every entry under the roots to the hash of its content, leaving
// out the alias folder, so an added, changed or removed path shows up.
func snapshot(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	seen := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == DirName {
					return filepath.SkipDir
				}
				seen[p] = "dir"
				return nil
			}
			data, err := os.ReadFile(p)
			sum := sha256.Sum256(data)
			seen[p] = hex.EncodeToString(sum[:])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return seen
}

func writeFixture(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHistoryUnchangedByEveryOperation(t *testing.T) {
	s, dir := newStore(t)
	transcripts := t.TempDir()
	writeFixture(t, dir, map[string]string{
		"sessions/" + sid + "/events.jsonl": "{\"e\":1}\n",
		"sessions-ledger.html":              "<html>ledger</html>",
		"session-families.json":             `{"families":{}}`,
		"features/feat-1.html":              "<html>feature</html>",
	})
	writeFixture(t, transcripts, map[string]string{"project/" + sid + ".jsonl": "{\"type\":\"custom-title\"}\n"})
	worktree.EnsureWipnoteGitignore(filepath.Dir(dir)) // the first write would
	before := snapshot(t, dir, transcripts)
	ops := map[string]func() error{
		"auto":   func() error { _, err := s.Write(sid, Record{Alias: "a", Source: SourceAuto}); return err },
		"set":    func() error { _, err := s.Set(sid, "b"); return err },
		"locked": func() error { _, err := s.Write(sid, Record{Alias: "c", Source: SourceAuto}); return err },
		"get":    func() error { _, _, err := s.Get(sid); return err },
		"unlock": func() error { _, err := s.Unlock(sid); return err },
	}
	for _, name := range []string{"auto", "set", "locked", "get", "unlock"} {
		if err := ops[name](); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if after := snapshot(t, dir, transcripts); !maps.Equal(before, after) {
			t.Errorf("%s changed history: %v -> %v", name, before, after)
		}
	}
}

func TestReadRejectsIncompleteRecord(t *testing.T) {
	s, dir := newStore(t)
	for _, body := range []string{"null", "{}", `{"alias":"x"}`, `{"session_id":"` + sid + `"}`} {
		writeFixture(t, dir, map[string]string{DirName + "/" + sid + ".json": body})
		if r, _, err := s.Get(sid); err == nil {
			t.Errorf("Get accepted %s as %+v", body, r)
		}
		if _, err := s.Set(sid, "new"); err == nil {
			t.Errorf("Set overwrote %s", body)
		}
	}
}

func TestSymlinkedAliasFolderIsRefused(t *testing.T) {
	s, dir := newStore(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, DirName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := s.Set(sid, "a"); err == nil {
		t.Error("Set followed the symlink")
	}
	if _, err := s.Write(sid, Record{Alias: "a", Source: SourceAuto}); err == nil {
		t.Error("Write followed the symlink")
	}
	if _, err := s.Unlock(sid); err == nil {
		t.Error("Unlock followed the symlink")
	}
	if _, _, err := s.Get(sid); err == nil {
		t.Error("Get followed the symlink")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("outside folder has %d entries, err=%v", len(entries), err)
	}
}

func TestConcurrentWritersLeaveOneWholeFile(t *testing.T) {
	_, dir := newStore(t)
	names := []string{strings.Repeat("a", 48), "b"}
	const rounds = 40
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			s := NewStore(dir)
			for i := 0; i < rounds; i++ {
				if _, err := s.Set(sid, name); err != nil {
					t.Error(err)
				}
			}
		}(name)
	}
	wg.Wait()
	raw, err := os.ReadFile(filepath.Join(dir, "session-aliases", sid+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var got Record
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("torn file: %v: %q", err, raw)
	}
	if got.Alias != names[0] && got.Alias != names[1] {
		t.Errorf("alias = %q", got.Alias)
	}
	if got.Revision != 2*rounds {
		t.Errorf("revision = %d, want %d (lost update)", got.Revision, 2*rounds)
	}
}
