package sessionalias

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The ignore file of a store made before aliases existed lacks their folder, so
// the first write must add it: 'git add -A' would stage private names.
func TestFirstRecordIsIgnoredInAnOldStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	s, dir := newStore(t)
	writeFixture(t, dir, map[string]string{".gitignore": "sessions/\n", "features/feat-1.html": "x"})
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", filepath.Dir(dir)}, args...)...)
		// A GIT_DIR from the caller would send 'git init' to a real repository.
		cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	if _, err := s.Set(sid, "private name"); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	if staged := git("diff", "--cached", "--name-only"); strings.Contains(staged, DirName) || !strings.Contains(staged, "feat-1") {
		t.Errorf("staged:\n%s", staged)
	}
}

// Rules that cannot be made current stop the write.
func TestNoRecordWithoutIgnoreRules(t *testing.T) {
	s, dir := newStore(t)
	if err := os.Mkdir(filepath.Join(dir, ".gitignore"), 0o755); err != nil { // not a file, so not updated
		t.Fatal(err)
	}
	if _, err := s.Set(sid, "private name"); err == nil {
		t.Error("wrote a record that git does not ignore")
	}
}

// A disk that ignores case opens one session's record for another ID.
func TestRecordOfAnotherSessionIsRefused(t *testing.T) {
	s, dir := newStore(t)
	other := strings.ToUpper(sid)
	path := filepath.Join(dir, DirName, sid+".json")
	writeFixture(t, dir, map[string]string{DirName + "/" + sid + ".json": `{"session_id":"` + other + `","alias":"theirs"}`})
	before, _ := os.ReadFile(path)
	if r, _, err := s.Get(sid); err == nil {
		t.Errorf("Get returned %+v", r)
	}
	if _, err := s.Set(sid, "mine"); err == nil {
		t.Error("Set overwrote another session's record")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("record changed to %s", after)
	}
}

func TestSymlinkedRecordIsRefused(t *testing.T) {
	s, dir := newStore(t)
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte(`{"session_id":"`+sid+`","alias":"outside"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, DirName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, DirName, sid+".json")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if r, _, err := s.Get(sid); err == nil {
		t.Errorf("read through the symlink: %+v", r)
	}
	if _, err := s.Set(sid, "mine"); err == nil {
		t.Error("Set replaced the symlink")
	}
}
