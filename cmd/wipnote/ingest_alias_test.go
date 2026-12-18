package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/sessionalias"
)

// aliasProject is a store in a new folder, with generated titles on or off.
func aliasProject(t *testing.T, generate string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".wipnote")
	if err := os.MkdirAll(filepath.Join(dir, "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := `{"session_titles":{"generate":` + generate + `}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// Ingesting from one project a session of another uses the other's setting and
// store. A session of no known project is named nowhere.
func TestIngestNamesASessionInItsOwnProject(t *testing.T) {
	const sid = "6666ffff-0000-0000-0000-000000000006"
	for _, c := range []struct{ here, there, want string }{
		{"true", "false", ""}, {"false", "true", "tidy the docs 6666"},
	} {
		t.Setenv("HOME", t.TempDir())
		here, there := aliasProject(t, c.here), aliasProject(t, c.there)
		prev := projectDirFlag
		projectDirFlag = here
		t.Cleanup(func() { projectDirFlag = prev })
		for cwd, want := range map[string]string{there: c.want, "": "", "/no/such/project": ""} {
			path := filepath.Join(t.TempDir(), "-folder", sid+".jsonl")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			line := `{"type":"user","uuid":"u1","cwd":"` + cwd + `","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"tidy the docs"}}` + "\n"
			if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(filepath.Join(there, ".wipnote", sessionalias.DirName)); err != nil {
				t.Fatal(err)
			}
			if _, _, err := ingestFile(setupIngestTitleDB(t), ingest.SessionFile{SessionID: sid, Path: path}, false); err != nil {
				t.Fatal(err)
			}
			for root, alias := range map[string]string{here: "", there: want} {
				r, _, err := sessionalias.NewStore(filepath.Join(root, ".wipnote")).Get(sid)
				if err != nil || r.Alias != alias {
					t.Errorf("cwd %q: alias in %s = %q (%v), want %q", cwd, root, r.Alias, err, alias)
				}
			}
		}
	}
}
