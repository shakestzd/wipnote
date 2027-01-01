package scratch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeep_SavesSkippedFileAndPinsIt(t *testing.T) {
	e := newEnv(t)
	file := e.write("clone/notes/run.sh", "echo hi\n")
	e.write("clone/go.mod", "module x\n")
	e.write("top.md", "draft\n")
	e.capture("")

	d, err := Keep(e.store, file)
	if err != nil {
		t.Fatal(err)
	}
	if d.SessionID != testSession || d.Path != "clone/notes/run.sh" || d.CopyPath != e.copyPath(d.Path) {
		t.Errorf("kept = %+v", d)
	}
	if got, _ := os.ReadFile(e.copyPath(d.Path)); string(got) != "echo hi\n" {
		t.Errorf("copy = %q", got)
	}
	// The next pass skips the file again and must keep the copy and the pin.
	m, _ := e.capture("")
	r := row(t, m, d.Path)
	if !r.Saved || !r.Pinned || r.State != StatePresent || r.Kind != KindScript || len(r.SHA256) != 64 {
		t.Errorf("row after the next pass = %+v, want saved, pinned and present", r)
	}
	if !row(t, m, "top.md").Saved || row(t, m, "top.md").Pinned {
		t.Error("keep changed another row")
	}
}

func TestKeep_PinsAnAlreadySavedDraftAndItsItems(t *testing.T) {
	e := newEnv(t)
	file := e.write("draft.md", "x\n")
	e.capture("item-1")
	if _, err := Keep(e.store, file); err != nil {
		t.Fatal(err)
	}
	m, err := Load(e.store, testSession)
	if r := row(t, m, "draft.md"); err != nil || !r.Pinned || len(r.WorkItems) != 1 {
		t.Errorf("row = %+v, %v, want pinned with its item", r, err)
	}
}

func TestKeep_Refuses(t *testing.T) {
	e := newEnv(t)
	e.write("a.md", "x\n")
	e.capture("")
	outside := filepath.Join(filepath.Dir(e.pad), "outside.sh")
	sibling := filepath.Join(filepath.Dir(e.pad), "scratchpad-two", "x.sh")
	for _, p := range []string{outside, sibling} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(e.pad, "link.sh")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(sibling), filepath.Join(e.pad, "linkdir")); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		file string
		want error
	}{
		"secret":         {e.write("env.sh", "export API_TOKEN=abcdef1234567890\n"), ErrSecret},
		"outside":        {outside, ErrOutsideScratchpad},
		"sibling folder": {sibling, ErrOutsideScratchpad},
		"climbing path":  {e.pad + "/../outside.sh", ErrOutsideScratchpad},
		"link":           {link, ErrNotRegular},
		"through a link": {filepath.Join(e.pad, "linkdir", "x.sh"), ErrOutsideScratchpad},
		"folder":         {e.pad, ErrNotRegular},
		"too large":      {e.write("big.csv", strings.Repeat("x", MaxFileBytes+1)), ErrTooLarge},
		"relative":       {"a.md", ErrNotAbsolute},
		"no such file":   {filepath.Join(e.pad, "nope"), os.ErrNotExist},
	} {
		if _, err := Keep(e.store, c.file); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(e.sessionDir(), "files"))
	if len(entries) != 1 {
		t.Errorf("files/ = %v, want only a.md", entries)
	}
}

func TestKeep_RefusesPastTheSessionCap(t *testing.T) {
	e := newEnv(t)
	file := e.write("a.sh", "x\n")
	e.put(testSession, Row{Path: "full.md", Saved: true, Size: MaxSessionBytes, State: StatePresent})
	if _, err := Keep(e.store, file); !errors.Is(err, ErrSessionFull) {
		t.Errorf("err = %v, want ErrSessionFull", err)
	}
	if e.hasCopy("a.sh") {
		t.Error("a refused file was copied")
	}
}

// A kept file whose content another row expired stays kept on the next pass.
func TestKeep_SurvivesAnExpiredTwin(t *testing.T) {
	e := newEnv(t)
	file := e.write("kept.md", "same\n")
	e.capture("")
	d, err := Keep(e.store, file)
	if err != nil {
		t.Fatal(err)
	}
	if err := Update(e.store, testSession, func(m *Manifest) error {
		m.Files = append(m.Files, Row{Path: "twin.md", SHA256: d.SHA256, State: StateExpired})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.touch("kept.md")
	m, _ := e.capture("")
	if r := row(t, m, "kept.md"); !r.Saved || !r.Pinned {
		t.Errorf("row = %+v, want it still saved and pinned", r)
	}
}
