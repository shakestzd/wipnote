package retention

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func writeSessionFile(t *testing.T, dir, id, name, text string) {
	t.Helper()
	path := filepath.Join(dir, "sessions", id, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantRestored(t *testing.T, dir, id string, want map[string]string) {
	t.Helper()
	if err := ExtractArchive(dir, id); err != nil {
		t.Fatal(err)
	}
	for name, text := range want {
		if got, err := os.ReadFile(filepath.Join(dir, "sessions", id, name)); err != nil || string(got) != text {
			t.Errorf("%s = %q, %v, want %q", name, got, err, text)
		}
	}
}

// The folder can come back after its session was archived, by a restore or a
// late write. Archiving it again must keep both what it holds and what the
// archive already had.
func TestArchiveSession_AgainKeepsBothVersionsFiles(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "a.txt", "first")
	writeSessionFile(t, dir, id, "b.txt", "stays")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, dir, id, "a.txt", "edited")
	writeSessionFile(t, dir, id, "notes/c.txt", "new")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	wantRestored(t, dir, id, map[string]string{"a.txt": "edited", "b.txt": "stays", "notes/c.txt": "new"})
}

func TestArchiveSession_ManyAtOnceLoseNothing(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	want := map[string]string{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		want[name] = "text " + name
		writeSessionFile(t, dir, id, name, want[name])
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := ArchiveSession(dir, id, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	wantRestored(t, dir, id, want)
}

// A restored session can go on and gain events before it is archived again.
func TestArchiveSession_WithEventsKeepsTheEarlierFiles(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "notes.txt", "mine")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, dir, id, "events.ndjson", "{}\n")
	writeSessionFile(t, dir, id, ".index-offset", "3")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions", id)); err == nil {
		t.Fatal("not archived")
	}
	wantRestored(t, dir, id, map[string]string{"notes.txt": "mine", "events.ndjson": "{}\n"})
}

func TestArchiveSession_KeepsAFileWrittenDuringTheArchive(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "a.txt", "first")
	beforeRemoval = func() { writeSessionFile(t, dir, id, "late.txt", "late") }
	t.Cleanup(func() { beforeRemoval = func() {} })
	if err := ArchiveSession(dir, id, false); err == nil {
		t.Error("the folder that stays is not reported")
	}
	if got, err := os.ReadFile(filepath.Join(dir, "sessions", id, "late.txt")); err != nil || string(got) != "late" {
		t.Errorf("late file: %q, %v", got, err)
	}
}

// The archive under archive/ can be in git. A session's other files can quote
// prompts and tool calls, so they must not be in it.
func TestArchiveSession_KeepsOtherFilesApartFromTheEvents(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "events.ndjson", "{}\n")
	writeSessionFile(t, dir, id, ".index-offset", "3")
	writeSessionFile(t, dir, id, "handoff.md", "private")
	writeSessionFile(t, dir, id, "notes/a.txt", "deep")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	events, err := FindArchive(dir, id)
	if err != nil || filepath.Base(filepath.Dir(filepath.Dir(events))) != "archive" {
		t.Fatalf("events archive %q, %v", events, err)
	}
	if err := extractTarGz(events, filepath.Join(dir, "probe")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadDir(filepath.Join(dir, "probe", id)); len(got) != 1 || got[0].Name() != "events.ndjson" {
		t.Errorf("the archive that git can hold has %v", got)
	}
	private := filepath.Join(dir, "session-files")
	if ignore, err := os.ReadFile(filepath.Join(private, ".gitignore")); err != nil || string(ignore) != "*\n" {
		t.Errorf("ignore rule %q, %v", ignore, err)
	}
	if info, err := os.Stat(filepath.Join(private, id+".tar.gz")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("private archive: %v, %v", info, err)
	}
	wantRestored(t, dir, id, map[string]string{"events.ndjson": "{}\n", "handoff.md": "private", "notes/a.txt": "deep"})
	if _, err := os.Stat(filepath.Join(dir, "sessions", id, ".index-offset")); !os.IsNotExist(err) {
		t.Errorf("a restored offset would hide the events from the indexer: %v", err)
	}
}

func TestArchiveSession_KeepsAFileChangedDuringTheArchive(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "a.txt", "first")
	beforeRemoval = func() { writeSessionFile(t, dir, id, "a.txt", "edited later") }
	t.Cleanup(func() { beforeRemoval = func() {} })
	if err := ArchiveSession(dir, id, false); err == nil {
		t.Error("the folder that stays is not reported")
	}
	if got, err := os.ReadFile(filepath.Join(dir, "sessions", id, "a.txt")); err != nil || string(got) != "edited later" {
		t.Errorf("edited file: %q, %v", got, err)
	}
}

// A rename that changes only the case is one file on a disk that ignores case.
func TestArchiveSession_CaseOnlyRenameKeepsTheEdit(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "Notes", "old")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, dir, id, "notes", "edited")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	wantRestored(t, dir, id, map[string]string{"notes": "edited"})
}

// A second restore must not undo an edit made after the first.
func TestExtractArchive_KeepsALiveFile(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "a.txt", "archived")
	writeSessionFile(t, dir, id, "b.txt", "other")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the same files again are no problem
		if err := ExtractArchive(dir, id); err != nil {
			t.Fatal(err)
		}
	}
	writeSessionFile(t, dir, id, "a.txt", "edited")
	if err := os.Remove(filepath.Join(dir, "sessions", id, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if err := ExtractArchive(dir, id); err == nil {
		t.Error("nothing says that a file was not restored")
	}
	for name, want := range map[string]string{"a.txt": "edited", "b.txt": "other"} {
		if got, err := os.ReadFile(filepath.Join(dir, "sessions", id, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
}

func TestArchiveSession_AFolderReplacesAFile(t *testing.T) {
	const id = "sess-old"
	dir := filepath.Join(t.TempDir(), ".wipnote")
	writeSessionFile(t, dir, id, "notes", "old")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, dir, id, "notes/a.txt", "new")
	if err := ArchiveSession(dir, id, false); err != nil {
		t.Fatal(err)
	}
	wantRestored(t, dir, id, map[string]string{"notes/a.txt": "new"})
}

func TestRemoveListed_KeepsAFileThatReplacedAFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(path), os.WriteFile(path, []byte("new"), 0o644)); err != nil {
		t.Fatal(err)
	}
	if err := removeListed([]sessionEntry{{rel: "notes", path: path, info: info}}); err == nil {
		t.Error("the change was not reported")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("notes = %q, %v", got, err)
	}
}
