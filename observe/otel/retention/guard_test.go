package retention

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// A resumed session keeps an old completed row and a marker that covers its
// file, so only its id says that it is live.
func TestSweepKeepsActiveSessionWithCompletedRow(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".wipnote")
	old := time.Now().Add(-40 * 24 * time.Hour)
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE sessions (session_id TEXT, status TEXT, completed_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{"live", "ended"} {
		mkSession(t, root, sid, "{}\n", 3, old)
		if _, err := db.Exec(`INSERT INTO sessions VALUES (?, 'completed', ?)`, sid, old.UTC().Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Sweep(db, root, "live", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "sessions", "live", "events.ndjson")); err != nil {
		t.Errorf("the active session lost its events: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "sessions", "ended", "events.ndjson")); !os.IsNotExist(err) {
		t.Errorf("the ended session still has its events: %v", err)
	}
}

// Main removed a linked session folder as a link. Removing files by name goes
// through the link, so an archive must refuse it.
func TestArchiveSessionRefusesLinkedFolder(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	mkSession(t, other, "target", "{}\n", 3, time.Now())
	target := filepath.Join(other, "sessions", "target")
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "sessions", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveSession(root, "linked", false); err == nil {
		t.Error("want an error for a linked session folder")
	}
	for _, name := range []string{"events.ndjson", ".index-offset"} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Errorf("the link target lost %s: %v", name, err)
		}
	}
}

// An event written after the copy is not in the archive, so the live file must
// stay and the incomplete archive must go.
func TestRemoveArchivedKeepsFileThatGrew(t *testing.T) {
	root := t.TempDir()
	mkSession(t, root, "s", "{}\n", 3, time.Now().Add(-time.Hour))
	dir := filepath.Join(root, "sessions", "s")
	events := filepath.Join(dir, "events.ndjson")
	archive := filepath.Join(root, "s.tar.gz")
	before, err := os.Stat(events)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeArchivePart(archive, "s", events); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(events, []byte("{}\n{\"new\":1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeArchived(dir, archive, before); err == nil {
		t.Error("want an error when the events changed during the archive")
	}
	if b, err := os.ReadFile(events); err != nil || string(b) != "{}\n{\"new\":1}\n" {
		t.Errorf("live events = %q, %v", b, err)
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Errorf("the incomplete archive is still there: %v", err)
	}
}

// A restored session goes back to the archive with its old events in front, so
// the later part replaces the earlier ones instead of adding to them.
func TestRestoreAfterSecondArchiveHasNoDuplicates(t *testing.T) {
	root := t.TempDir()
	events := filepath.Join(root, "sessions", "s", "events.ndjson")
	restored := func(want string) {
		t.Helper()
		if err := ExtractArchive(root, "s"); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(events); err != nil || string(b) != want {
			t.Fatalf("restored %q, %v, want %q", b, err, want)
		}
	}
	archive := func(content string) {
		t.Helper()
		mkSession(t, root, "s", content, len(content), time.Now())
		if _, err := ArchiveSession(root, "s", false); err != nil {
			t.Fatal(err)
		}
	}
	archive("a\n")
	restored("a\n")
	archive("a\n")
	restored("a\n")
	archive("a\nb\n")
	restored("a\nb\n")
	archive("a\nb\n")
	archive("c\n") // the session went on after its telemetry left
	restored("a\nb\nc\n")
}

func TestRestoreFailureKeepsLiveEvents(t *testing.T) {
	root := t.TempDir()
	for _, part := range []string{"a\n", "b\n"} {
		mkSession(t, root, "s", part, len(part), time.Now())
		if _, err := ArchiveSession(root, "s", false); err != nil {
			t.Fatal(err)
		}
	}
	parts, err := filepath.Glob(filepath.Join(root, "archive", "*", "s.part-*.tar.gz"))
	if err != nil || len(parts) != 1 {
		t.Fatalf("parts = %v, %v", parts, err)
	}
	if err := os.WriteFile(parts[0], []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	mkSession(t, root, "s", "live\n", 5, time.Now())
	if err := ExtractArchive(root, "s"); err == nil {
		t.Fatal("want an error for a broken part")
	}
	dir := filepath.Join(root, "sessions", "s")
	if b, err := os.ReadFile(filepath.Join(dir, "events.ndjson")); err != nil || string(b) != "live\n" {
		t.Errorf("live events = %q, %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".restore-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// A collector keeps its file open, so a restore must not swap the file under it.
func TestRestoreKeepsOpenWriter(t *testing.T) {
	root := t.TempDir()
	mkSession(t, root, "s", "a\n", 2, time.Now())
	if _, err := ArchiveSession(root, "s", false); err != nil {
		t.Fatal(err)
	}
	mkSession(t, root, "s", "", 0, time.Now())
	events := filepath.Join(root, "sessions", "s", "events.ndjson")
	writer, err := os.OpenFile(events, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := ExtractArchive(root, "s"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString("b\n"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(events); err != nil || string(b) != "a\nb\n" {
		t.Errorf("events = %q, %v, want both lines", b, err)
	}
}

// A process that dies while it compresses leaves its file behind. The retry and
// the restore must work next to it. A pipe holds the first archive half done.
func TestInterruptedArchiveDoesNotBlockRestore(t *testing.T) {
	root := t.TempDir()
	mkSession(t, root, "s", "a\n", 2, time.Now())
	month := filepath.Join(root, "archive", time.Now().Format("2006-01"))
	if err := os.MkdirAll(month, 0o755); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no named pipes: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = writeArchivePart(filepath.Join(month, "s.tar.gz"), "s", pipe)
	}()
	for files := 0; files == 0; time.Sleep(time.Millisecond) {
		entries, err := os.ReadDir(month)
		if err != nil {
			t.Fatal(err)
		}
		files = len(entries)
	}

	if _, err := ArchiveSession(root, "s", false); err != nil {
		t.Errorf("retry: %v", err)
	}
	if err := ExtractArchive(root, "s"); err != nil {
		t.Errorf("restore: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "sessions", "s", "events.ndjson")); err != nil || string(b) != "a\n" {
		t.Errorf("events = %q, %v", b, err)
	}
	w, err := os.OpenFile(pipe, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	<-done
	if left, _ := filepath.Glob(filepath.Join(month, ".*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// The telemetry writer holds the lock while it appends. The delete must wait
// for it, and then see the new event.
func TestRemoveArchivedWaitsForWriter(t *testing.T) {
	root := t.TempDir()
	mkSession(t, root, "s", "a\n", 2, time.Now().Add(-time.Hour))
	dir := filepath.Join(root, "sessions", "s")
	events := filepath.Join(dir, "events.ndjson")
	before, err := os.Stat(events)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := os.OpenFile(events, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := syscall.Flock(int(writer.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- removeArchived(dir, filepath.Join(root, "none.tar.gz"), before) }()
	time.Sleep(200 * time.Millisecond)
	if _, err := writer.WriteString("b\n"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(writer.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Error("want an error for the event written during the wait")
	}
	if b, err := os.ReadFile(events); err != nil || string(b) != "a\nb\n" {
		t.Errorf("events = %q, %v", b, err)
	}
}

// The live telemetry is gone by then, so a ledger that misses the archive must
// not go unnoticed.
func TestArchiveReportsLedgerFailure(t *testing.T) {
	const sid = "0f8fad5b-d9cb-469f-a165-70867728950e"
	root := t.TempDir()
	mkSession(t, root, sid, "a\n", 2, time.Now())
	if err := os.Mkdir(filepath.Join(root, "sessions-ledger.html"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	_, err = ArchiveSession(root, sid, false)
	os.Stderr = old
	w.Close()
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "ledger") {
		t.Errorf("stderr = %q, want a report about the ledger", out)
	}
}

// A command announces what this result says.
func TestArchiveSessionReportsSkip(t *testing.T) {
	root := t.TempDir()
	mkSession(t, root, "behind", "a\n", 1, time.Now())
	mkSession(t, root, "ready", "a\n", 2, time.Now())
	for _, tc := range []struct {
		sid          string
		dryRun, want bool
	}{{"none", false, false}, {"behind", false, false}, {"ready", true, false}, {"ready", false, true}} {
		if archived, err := ArchiveSession(root, tc.sid, tc.dryRun); err != nil || archived != tc.want {
			t.Errorf("%s, dry run %v: archived %v, %v, want %v", tc.sid, tc.dryRun, archived, err, tc.want)
		}
	}
}
