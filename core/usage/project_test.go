package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/shakestzd/wipnote/core/paths"
)

// claudeFolder is the folder name that Claude Code gives dir. It is written
// apart from the code under test: one dash for each UTF-16 unit.
func claudeFolder(dir string) string {
	var b strings.Builder
	for _, u := range utf16.Encode([]rune(dir)) {
		if u < 128 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", rune(u)) {
			b.WriteByte(byte(u))
			continue
		}
		b.WriteByte('-')
	}
	return b.String()
}

// startedIn is the transcript line that says where a session started.
func startedIn(dir string) string { return fmt.Sprintf(`{"type":"user","cwd":%q}`, dir) }

// projectTranscript is where Claude Code files a session that started in the
// project folder of store.
func projectTranscript(root, store, session string) string {
	return filepath.Join(root, claudeFolder(filepath.Dir(store)), session+".jsonl")
}

// projectFixture is a project folder, the folders around it and the transcripts.
type projectFixture struct {
	t                   *testing.T
	base, project, root string
	store               string // where the report finds the store
}

// session writes one call on each side of the switch, for a session that
// started in dir. 0 leaves that call out.
func (f *projectFixture) session(dir string, before, after int64) {
	f.t.Helper()
	id := fmt.Sprintf("s%d-%d", before, after)
	lines := []string{startedIn(dir)}
	if before > 0 {
		lines = append(lines, assistantLine(id+"b", storeSwitch.Add(-time.Hour), before, 0, 0, 0, 0, false))
	}
	if after > 0 {
		lines = append(lines, assistantLine(id+"a", storeSwitch.Add(time.Hour), after, 0, 0, 0, 0, false))
	}
	writeLines(f.t, filepath.Join(f.root, claudeFolder(dir), id+".jsonl"), lines...)
}

func (f *projectFixture) mkdir(dir string) string {
	f.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	return dir
}

// worktree is where wipnote puts a managed worktree.
func (f *projectFixture) worktree() string {
	return filepath.Join(f.project, ".claude", "worktrees", "w")
}

func (f *projectFixture) git(dir string, args ...string) {
	f.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", f.mkdir(dir), "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// linked makes dir a repository and returns a linked worktree of it beside it.
func (f *projectFixture) linked(dir string) string {
	f.t.Helper()
	f.git(dir, "init", "-q")
	f.git(dir, "commit", "-q", "--allow-empty", "-m", "x")
	wt := filepath.Join(f.base, "elsewhere", filepath.Base(dir)+"-wt")
	f.git(dir, "worktree", "add", "-q", wt)
	return wt
}

func newProjectFixture(t *testing.T, name string) *projectFixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &projectFixture{t: t, base: base, project: filepath.Join(base, filepath.FromSlash(name)), root: t.TempDir()}
	f.store = filepath.Join(f.project, ".wipnote")
	f.mkdir(filepath.Join(f.store, "features"))
	return f
}

func (f *projectFixture) cost() SwitchCost {
	f.t.Helper()
	if err := AppendThreshold(f.store, opened("person", 250_000, 1, storeSwitch)); err != nil {
		f.t.Fatal(err)
	}
	return reportOf(f.t, f.store, f.root, storeSwitch.Add(-20*24*time.Hour), storeSwitch.Add(8*24*time.Hour)).Cost
}

// projectCase arranges the sessions of one fixture.
type projectCase struct {
	project string // default "proj"
	arrange func(f *projectFixture)
	change  float64 // in percent
}

func checkChanges(t *testing.T, cases map[string]projectCase) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if c.project == "" {
				c.project = "proj"
			}
			f := newProjectFixture(t, c.project)
			c.arrange(f)
			if got := f.cost(); !got.Compared || math.Round(got.Change*100) != c.change {
				t.Errorf("before %+v after %+v change %+.0f%%, want %+.0f%%", got.Before, got.After, got.Change*100, c.change)
			}
		})
	}
}

// Every session that started in the project counts, whatever folder Claude
// Code filed it in.
func TestUnitsPerCall_CountsEverySessionOfTheProject(t *testing.T) {
	checkChanges(t, map[string]projectCase{
		"a worktree in the project": {"", func(f *projectFixture) { f.session(f.worktree(), 200_000, 80_000) }, -60},
		"a worktree and the checkout": {"", func(f *projectFixture) {
			f.session(f.worktree(), 200_000, 80_000)
			f.session(f.project, 50_000, 60_000)
		}, -44},
		"a subfolder": {"", func(f *projectFixture) { f.session(f.mkdir(filepath.Join(f.project, "sub")), 200_000, 80_000) }, -60},
		"asked through a symlink": {"", func(f *projectFixture) {
			f.session(f.project, 200_000, 80_000)
			link := filepath.Join(f.base, "link")
			if err := os.Symlink(f.project, link); err != nil {
				f.t.Fatal(err)
			}
			f.store = filepath.Join(link, ".wipnote")
		}, -60},
		"a relative project folder": {"", func(f *projectFixture) {
			f.session(f.project, 200_000, 80_000)
			f.t.Chdir(f.base)
			f.store = filepath.Join("proj", ".wipnote")
		}, -60},
		"an emoji in the path":                  {"a😀b", func(f *projectFixture) { f.session(f.project, 200_000, 80_000) }, -60},
		"a linked worktree outside the project": {"", func(f *projectFixture) { f.session(f.linked(f.project), 200_000, 80_000) }, -60},
		"an app-owned store": {"", func(f *projectFixture) {
			f.session(f.project, 50_000, 60_000)
			f.session(f.worktree(), 200_000, 80_000)
			owner, _, err := paths.CreateExternalStore(f.project, paths.OriginInit, nil)
			if err != nil {
				f.t.Fatal(err)
			}
			f.store = filepath.Join(owner, ".wipnote")
		}, -44},
	})
}

// No session of another project counts, however alike the paths are.
func TestUnitsPerCall_LeavesEveryOtherProjectOut(t *testing.T) {
	checkChanges(t, map[string]projectCase{
		"another project that encodes alike": {"x/proj", func(f *projectFixture) {
			f.session(f.project, 200_000, 80_000)
			f.session(f.mkdir(filepath.Join(f.base, "x-proj")), 10_000, 300_000)
		}, -60},
		"a sibling with the same prefix": {"", func(f *projectFixture) {
			f.session(f.worktree(), 200_000, 80_000)
			f.session(f.mkdir(f.project+"-copy"), 10_000, 300_000)
		}, -60},
		"a copy kept in a folder of another name": {"", func(f *projectFixture) {
			f.session(f.worktree(), 200_000, 80_000)
			writeLines(f.t, filepath.Join(f.root, "backup", "copy.jsonl"), startedIn(f.project),
				assistantLine("copy", storeSwitch.Add(time.Hour), 900_000, 0, 0, 0, 0, false))
		}, -60},
		"a linked worktree of another project": {"", func(f *projectFixture) {
			f.session(f.worktree(), 200_000, 80_000)
			f.session(f.linked(filepath.Join(f.base, "other")), 10_000, 300_000)
		}, -60},
	})
}

// The floor is a fact about a release, so its value stands here once more.
func TestFirstEventPossible_IsTheReleaseBeforeTheLog(t *testing.T) {
	e := func(at string) ThresholdRecord {
		when, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		return opened("s", 250_000, 1, when)
	}
	for at, counts := range map[string]bool{"2026-12-31T23:59:59Z": false, "2027-01-01T05:11:14Z": false, "2027-01-01T05:11:15Z": true} {
		if _, ok := (FreshLog{Thresholds: []ThresholdRecord{e(at)}}).SwitchedAt(); ok != counts {
			t.Errorf("an event at %s counts: %v, want %v", at, ok, counts)
		}
	}
}

// The comparison says that the store does not switch now.
func TestSwitchCost_SaysWhetherTheStoreIsOff(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no user config
	for mode, off := range map[string]bool{"auto": false, "off": true, "ask": false} {
		store := filepath.Join(t.TempDir(), ".wipnote")
		if err := AppendThreshold(store, opened("s", 250_000, 1, storeSwitch)); err != nil {
			t.Fatal(err)
		}
		writeLines(t, filepath.Join(store, "config.json"), `{"usage":{"fresh_start":"`+mode+`"}}`)
		data, err := json.Marshal(newAggregate().FreshStart(ReadFreshLog(store), storeSwitch, storeSwitch.Add(time.Hour)).Cost)
		if err != nil || strings.Contains(string(data), `"store_off":true`) != off {
			t.Errorf("fresh_start %s: %s %v, want store_off %v", mode, data, err, off)
		}
	}
}
