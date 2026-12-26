package retention

import (
	"os"
	"path/filepath"
	"testing"
)

// Only a search that saw every folder may answer "no archive".
func TestFindArchiveReportsWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	if path, err := FindArchive(dir, "sess-old"); path != "" || err != nil {
		t.Errorf("no archive folder: %q, %v", path, err)
	}
	month := filepath.Join(dir, "archive", "2026-01")
	if err := os.MkdirAll(month, 0o755); err != nil {
		t.Fatal(err)
	}
	if path, err := FindArchive(dir, "sess-old"); path != "" || err != nil {
		t.Errorf("empty month: %q, %v", path, err)
	}
	// A link to itself fails for every user, unlike a closed folder.
	loop := filepath.Join(month, "sess-old.tar.gz")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if path, err := FindArchive(dir, "sess-old"); err == nil {
		t.Errorf("unreadable entry answered %q", path)
	}
	if err := os.RemoveAll(filepath.Join(dir, "archive")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "archive"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if path, err := FindArchive(dir, "sess-old"); err == nil {
		t.Errorf("unreadable archive folder answered %q", path)
	}
}
