package workshop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var made = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func put(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustNew(t testing.TB, s Store, project, name, purpose string) Entry {
	t.Helper()
	e, err := s.New(project, Entry{Name: name, Purpose: purpose, Project: "/code/" + project, WorkItem: "feat-1", CreatedAt: made})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestNew_RecordsTheEntry(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "workshop")}
	e := mustNew(t, s, "p1", "sync-tool", "  Copy rows between stores ")
	if e.Path != filepath.Join(s.Dir, "p1", "sync-tool") {
		t.Fatalf("path = %s", e.Path)
	}
	got, err := s.Get("p1", "sync-tool")
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{Name: "sync-tool", Purpose: "Copy rows between stores", Project: "/code/p1", WorkItem: "feat-1", CreatedAt: made, Path: e.Path}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestNew_Refuses(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "workshop")}
	for _, name := range []string{"", ".", "..", "../x", "a/b", `a\b`, ".hidden", "-flag", "a b", "a\nb", strings.Repeat("x", 65)} {
		if _, err := s.New("p1", Entry{Name: name, Purpose: "x", CreatedAt: made}); !errors.Is(err, ErrName) {
			t.Errorf("name %q: err = %v, want ErrName", name, err)
		}
	}
	for _, purpose := range []string{"", "  ", "two\nlines"} {
		if _, err := s.New("p1", Entry{Name: "ok", Purpose: purpose, CreatedAt: made}); !errors.Is(err, ErrPurpose) {
			t.Errorf("purpose %q: err = %v, want ErrPurpose", purpose, err)
		}
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Errorf("a refused entry left %s behind (%v)", s.Dir, err)
	}
}

func TestNew_TakenNameReturnsTheExistingEntry(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	first := mustNew(t, s, "p1", "tool", "The first purpose")
	put(t, filepath.Join(first.Path, "a.py"), "x")
	_, err := s.New("p1", Entry{Name: "tool", Purpose: "Another", CreatedAt: made})
	var taken *TakenError
	if !errors.As(err, &taken) || taken.Entry != first {
		t.Fatalf("err = %v, want a TakenError with %+v", err, first)
	}
	if !strings.Contains(err.Error(), first.Path) || !strings.Contains(err.Error(), "The first purpose") {
		t.Errorf("message names no path or purpose: %s", err)
	}
	mustNew(t, s, "p2", "tool", "Same name in another project")
}

// A folder made by hand, or one with a broken record, is still listed. The
// broken record is reported and does not hide the other entries.
func TestList(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if got, err := (Store{Dir: filepath.Join(s.Dir, "absent")}).List(); err != nil || len(got) != 0 {
		t.Fatalf("no workshop yet: %v, %v", got, err)
	}
	mustNew(t, s, "p2", "b", "B")
	mustNew(t, s, "p1", "a", "A")
	put(t, filepath.Join(s.Dir, "p1", "by-hand", "x.txt"), "x")
	put(t, filepath.Join(s.Dir, "p1", "broken", metaName), "{")
	got, err := s.List()
	var names []string
	for _, e := range got {
		names = append(names, filepath.Base(filepath.Dir(e.Path))+"/"+e.Name+":"+e.Purpose)
	}
	if want := "p1/a:A p1/broken: p1/by-hand: p2/b:B"; strings.Join(names, " ") != want {
		t.Errorf("listed %q, want %q", strings.Join(names, " "), want)
	}
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("err = %v, want one that names the broken record", err)
	}
}

func TestFind_WorkshopFirstThenScratch(t *testing.T) {
	base := t.TempDir()
	s := Store{Dir: filepath.Join(base, "workshop")}
	tool := mustNew(t, s, "p1", "sync-tool", "Copy rows")
	put(t, filepath.Join(tool.Path, "src", "main.py"), "import os\ndef upload(rows): pass\n")
	mustNew(t, s, "p2", "other", "Nothing to see")
	scratch := filepath.Join(base, "scratch")
	draft := filepath.Join(scratch, "sess-1", "files", "notes.md")
	put(t, draft, "intro\n"+strings.Repeat("upload rows ", 50)+"\n")
	put(t, filepath.Join(scratch, "sess-1", "manifest.json"), `{"upload":"rows"}`)

	hits, err := s.Find("UPLOAD rows", "", []Scratch{{Project: "/code/p2", Dir: scratch}}, 0)
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits = %+v, err %v; want 2", hits, err)
	}
	want := Hit{Kind: KindWorkshop, Project: "/code/p1", Name: "sync-tool", Purpose: "Copy rows", Path: tool.Path,
		File: filepath.Join(tool.Path, "src", "main.py"), Line: 2, Snippet: "def upload(rows): pass", Score: hits[0].Score}
	if hits[0] != want {
		t.Errorf("first hit = %+v\nwant %+v", hits[0], want)
	}
	if h := hits[1]; h.Kind != KindScratch || h.Project != "/code/p2" || h.Path != draft || h.File != draft || h.Line != 2 {
		t.Errorf("second hit = %+v", h)
	}
	if hits, _ := s.Find("upload rows", "", []Scratch{{Dir: scratch}}, 1); len(hits) != 1 || hits[0].Kind != KindWorkshop {
		t.Errorf("limit 1 gave %+v", hits)
	}
}

func TestFind_MatchesNameAndPurposeWithoutFiles(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	e := mustNew(t, s, "p1", "sync-tool", "Copy rows")
	for _, q := range []string{"sync-tool", "copy", "sync copy"} {
		hits, err := s.Find(q, "", nil, 0)
		if err != nil || len(hits) != 1 || hits[0].Path != e.Path || hits[0].Line != 0 || hits[0].File != "" {
			t.Errorf("%q: hits = %+v, err %v", q, hits, err)
		}
	}
}

func TestFind_Skips(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	e := mustNew(t, s, "p1", "tool", "Purpose")
	outside := filepath.Join(t.TempDir(), "secret.txt")
	put(t, outside, "needle")
	put(t, filepath.Join(e.Path, "bin"), "needle\x00")
	put(t, filepath.Join(e.Path, "node_modules", "m", "a.js"), "needle")
	put(t, filepath.Join(e.Path, ".git", "config"), "needle")
	put(t, filepath.Join(e.Path, "big.txt"), "needle"+strings.Repeat("x", MaxFileBytes))
	if err := os.Symlink(outside, filepath.Join(e.Path, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if hits, err := s.Find("needle", "p1", nil, 0); err != nil || len(hits) != 0 {
		t.Fatalf("hits = %+v, err %v; want none", hits, err)
	}
	put(t, filepath.Join(e.Path, "small.txt"), "needle")
	if hits, err := s.Find("needle", "p1", nil, 0); err != nil || len(hits) != 1 {
		t.Fatalf("hits = %+v, err %v; want the small file", hits, err)
	}
}

func TestFind_OneProject(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	mustNew(t, s, "p1", "mine", "Copy rows")
	mustNew(t, s, "p2", "theirs", "Copy rows")
	if hits, err := s.Find("copy", "p1", nil, 0); err != nil || len(hits) != 1 || hits[0].Name != "mine" {
		t.Errorf("hits in p1 = %+v, %v", hits, err)
	}
	if hits, err := s.Find("copy", "", nil, 0); err != nil || len(hits) != 2 {
		t.Errorf("hits in every project = %+v, %v", hits, err)
	}
}
