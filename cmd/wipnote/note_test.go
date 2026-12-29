package main

import (
	"bytes"
	"encoding/json"
	"github.com/shakestzd/wipnote/core/workitem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func noteFixture(t *testing.T) (*workitem.Project, string) {
	t.Helper()
	dir := setupTestProject(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WIPNOTE_SESSION_ID", "session-testing")
	t.Setenv("CODEX_THREAD_ID", "session-testing")
	p, err := workitem.Open(filepath.Join(dir, ".wipnote"), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(); projectDirFlag = "" })
	n, err := p.Features.Create("Progress")
	if err != nil {
		t.Fatal(err)
	}
	projectDirFlag = dir
	return p, n.ID
}

func runNoteTest(t *testing.T, args ...string) (string, error) {
	t.Helper()
	dir := projectDirFlag
	root := buildRoot()
	projectDirFlag = dir
	root.PersistentPreRunE = nil
	root.PersistentPostRunE = nil
	var b bytes.Buffer
	root.SetOut(&b)
	root.SetErr(&b)
	root.SetArgs(append([]string{"note"}, args...))
	err := root.Execute()
	return b.String(), err
}
func noteOK(t *testing.T, args ...string) string {
	t.Helper()
	s, e := runNoteTest(t, args...)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestNoteKindsAndList(t *testing.T) {
	p, id := noteFixture(t)
	b, e := p.Bugs.Create("Broken")
	if e != nil {
		t.Fatal(e)
	}
	s, e := p.Spikes.Create("Explore")
	if e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{id, b.ID, s.ID} {
		noteOK(t, key, "--kind", "next", "obsolete")
		noteOK(t, key, "--kind", "verified", "a < b & c")
		noteOK(t, key, "--kind", "next", "ship")
		out := noteOK(t, "list", key, "--json")
		var rows []struct {
			Kind, Text, Time string
			Session          string `json:"session_id"`
		}
		if e := json.Unmarshal([]byte(out), &rows); e != nil || len(rows) != 2 {
			t.Fatal(out, e)
		}
		if rows[0].Kind != "verified" || rows[0].Text != "a < b & c" || rows[0].Session != "session-testing" || rows[1].Text != "ship" {
			t.Fatal(out)
		}
		if _, e := time.Parse(time.RFC3339, rows[0].Time); e != nil || !strings.HasSuffix(rows[0].Time, "Z") {
			t.Fatal(out)
		}
		plain := noteOK(t, "list", key)
		if strings.Contains(plain, "obsolete") || !strings.Contains(plain, "ship") {
			t.Fatal(plain)
		}
	}
}
func TestNoteLimits(t *testing.T) {
	_, id := noteFixture(t)
	s := strings.Repeat("界", 600)
	noteOK(t, id, "--kind", "state", s)
	if _, e := runNoteTest(t, id, "--kind", "state", s+"x"); e == nil || !strings.Contains(e.Error(), "600") {
		t.Fatal(e)
	}
	if _, e := runNoteTest(t, id, "--kind", "other", "bad"); e == nil {
		t.Fatal("accepted other")
	}
}
func TestContextPackNotes(t *testing.T) {
	p, id := noteFixture(t)
	pack := func() string {
		n, e := p.Features.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		return renderContextPack(n, "", 0, 0, nil, nil, nil, "## Where the work lives\n\n")
	}
	if !strings.Contains(pack(), "Where the work lives\n\n## State of work\n") || !strings.Contains(pack(), "no notes yet") {
		t.Fatal(pack())
	}
	for _, k := range []string{"state", "next", "decided", "failed", "verified"} {
		for _, v := range []string{"old", "new"} {
			noteOK(t, id, "--kind", k, k+"-"+v)
		}
	}
	out := pack()
	for _, s := range []string{"state-new", "next-new", "decided-old", "failed-old", "verified-old", "decided-new", "failed-new", "verified-new"} {
		if !strings.Contains(out, s) {
			t.Fatal(out)
		}
	}
	if strings.Contains(out, "state-old") || strings.Contains(out, "next-old") {
		t.Fatal(out)
	}
}

func TestNoteReadOnlyLock(t *testing.T) {
	p, id := noteFixture(t)
	lock := filepath.Join(p.Features.Dir(), id+".html.lock")
	if err := os.Chmod(lock, 0444); err != nil {
		t.Fatal(err)
	}
	if _, err := runNoteTest(t, id, "--kind", "verified", "example"); err == nil || !strings.Contains(err.Error(), ".html.lock") {
		t.Fatalf("want sidecar error, got %v", err)
	}
}

// A note goes into a tracked file and into every brief, so a credential or a
// home folder in it would spread.
func TestNoteRefusesSecretsAndHostPaths(t *testing.T) {
	_, id := noteFixture(t)
	for _, tc := range []struct{ name, text, want, leak string }{
		{"secret", "login works with token=example-secret", "credential", "example-secret"},
		{"key", "used sk-abcdefgh12345678 for the call", "credential", "abcdefgh12345678"},
		{"host path", "logs are in /Users/alice/proj/run.log", "host-local", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runNoteTest(t, id, "--kind", "state", tc.text)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a refusal that says %q", err, tc.want)
			}
			if tc.leak != "" && err != nil && strings.Contains(out+err.Error(), tc.leak) {
				t.Errorf("the refusal repeats the secret: %v", err)
			}
		})
	}
	if out := noteOK(t, "list", id); strings.TrimSpace(out) != "" {
		t.Errorf("a refused note was stored: %s", out)
	}
	noteOK(t, id, "--kind", "state", "docs show /Users/alice/proj as an example", "--allow-host-paths")
	if out := noteOK(t, "list", id); !strings.Contains(out, "/Users/alice/proj") {
		t.Errorf("--allow-host-paths did not store the note: %q", out)
	}
}
