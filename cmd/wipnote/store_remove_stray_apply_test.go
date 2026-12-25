package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/daemon"
	"github.com/shakestzd/wipnote/core/guardprofile"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/bgproc"
	"github.com/shakestzd/wipnote/internal/procsweep"
)

// realStrayLiveProcs is the check itself, which strayProject replaces.
var realStrayLiveProcs = strayLiveProcs

func stubStrayRename(t *testing.T, fn func(from, to string) error) {
	t.Helper()
	saved := strayRename
	strayRename = fn
	t.Cleanup(func() { strayRename = saved })
}

// strayRefused fails unless the command refused and the folder is still there.
func strayRefused(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := runCLI(t, append([]string{"store", "remove-stray", "--apply"}, args...)...)
	if err == nil {
		t.Fatalf("no refusal:\n%s", out)
	}
	if !strayExists(root) {
		t.Fatalf("the folder was moved: %v\n%s", err, out)
	}
	return out + err.Error()
}

// strayArchiveEmpty fails when the store's archive holds a moved folder.
func strayArchiveEmpty(t *testing.T, store string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(store, ".wipnote", "archive", "stray", "*-*")); len(left) != 0 {
		t.Fatalf("the archive kept %v", left)
	}
}

func TestStoreRemoveStray_NeverWritesToAnExistingArchivePolicy(t *testing.T) {
	const text = "a person's document\n"
	for _, linked := range []bool{true, false} {
		p, store := strayProject(t)
		strayFiles(t, p.code, "logs/a.log")
		policy := filepath.Join(store, ".wipnote", "archive", "stray", ".gitignore")
		if err := os.MkdirAll(filepath.Dir(policy), 0o755); err != nil {
			t.Fatal(err)
		}
		doc := policy
		if linked {
			doc = filepath.Join(p.base, "document.txt")
			if err := os.Symlink(doc, policy); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(doc, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		strayRefused(t, p.code) // the document does not make git ignore the archive
		if got, _ := os.ReadFile(doc); string(got) != text {
			t.Fatalf("linked=%v: the document now holds %q", linked, got)
		}
	}
}

func TestStoreRemoveStray_KeepsTheFolderWhenTheArchiveIsALink(t *testing.T) {
	p, store := strayProject(t)
	strayFiles(t, p.code, "logs/a.log")
	if err := os.Symlink(t.TempDir(), filepath.Join(store, ".wipnote", "archive")); err != nil {
		t.Fatal(err)
	}
	strayRefused(t, p.code)
}

func TestStoreRemoveStray_AFailedMoveLeavesTheStoreAlone(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	head := extGit(t, store, "rev-parse", "HEAD")
	stubStrayRename(t, func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	})
	if out := strayRefused(t, p.code); !strings.Contains(out, "another disk") {
		t.Errorf("the reason is not named: %s", out)
	}
	if _, err := os.Lstat(strayStoreProfile(store)); err == nil {
		t.Error("the store gained the profile")
	}
	if got := extGit(t, store, "rev-parse", "HEAD"); got != head {
		t.Error("the store gained a commit")
	}
	strayArchiveEmpty(t, store)
}

// A session can write between the check and the move.
func TestStoreRemoveStray_PutsBackAFolderThatChangedDuringTheMove(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, p externalProject, store string){
		"work item":        func(t *testing.T, p externalProject, _ string) { strayFiles(t, p.code, "features/item.html") },
		"other guards":     func(t *testing.T, p externalProject, _ string) { writeStrayProfile(t, p.code, "make other", "") },
		"profile in store": func(t *testing.T, _ externalProject, store string) { writeStrayProfile(t, store, "make test", "") },
	} {
		t.Run(name, func(t *testing.T) {
			p, store := strayProject(t)
			writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
			changed := false
			stubStrayRename(t, func(from, to string) error {
				if !changed {
					changed = true
					change(t, p, store)
				}
				return os.Rename(from, to)
			})
			strayRefused(t, p.code)
			if name == "work item" {
				if _, err := os.Stat(filepath.Join(p.code, ".wipnote", "features", "item.html")); err != nil {
					t.Fatalf("the work item is gone: %v", err)
				}
			}
			strayArchiveEmpty(t, store)
		})
	}
}

// A process can start between the check and the move.
func TestStoreRemoveStray_PutsBackAFolderAProcessStartedToUse(t *testing.T) {
	p, store := strayProject(t)
	strayFiles(t, p.code, "logs/a.log")
	strayLiveProcs = realStrayLiveProcs // strayProject's cleanup restores it
	stubStrayRename(t, func(from, to string) error {
		if from == filepath.Join(p.code, ".wipnote") {
			rec, err := json.Marshal(daemon.LeaseRecord{Format: 2, Token: "t", PID: 4000001, HeartbeatAt: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(daemon.LeasePath(p.code), rec, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return os.Rename(from, to)
	})
	out := strayRefused(t, p.code)
	if !strings.Contains(out, "pid 4000001") || !strings.Contains(out, daemon.LeasePath(p.code)) {
		t.Errorf("the reason does not name the process and its file:\n%s", out)
	}
	strayArchiveEmpty(t, store)
}

// The plan relied on the store's profile, which can change or go away.
func TestStoreRemoveStray_PutsBackWhenTheStoresProfileNoLongerHolds(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, store string) error{
		"gone":    func(_ *testing.T, store string) error { return os.Remove(strayStoreProfile(store)) },
		"changed": func(t *testing.T, store string) error { writeStrayProfile(t, store, "make other", ""); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			p, store := strayProject(t)
			writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
			writeStrayProfile(t, store, "go test ./...", "2026-12-18T10:00:00Z")
			stubStrayRename(t, func(from, to string) error {
				if from == filepath.Join(p.code, ".wipnote") {
					if err := change(t, store); err != nil {
						t.Fatal(err)
					}
				}
				return os.Rename(from, to)
			})
			strayRefused(t, p.code)
			strayArchiveEmpty(t, store)
		})
	}
}

// A session can still write to the moved file after the check. The store must get
// the bytes that were checked.
func TestStoreRemoveStray_InstallsTheProfileItChecked(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	want, err := os.ReadFile(strayStoreProfile(p.code))
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	// The process check is the last one, so it runs after the profile is read.
	strayLiveProcs = func(root string) ([]bgproc.Proc, error) {
		if root != p.code {
			changed = true
			writeStrayProfile(t, root, "make other", "")
		}
		return nil, nil
	}
	if out, err := runCLI(t, "store", "remove-stray", "--apply", p.code); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !changed {
		t.Fatal("the moved profile was never changed")
	}
	if got, _ := os.ReadFile(strayStoreProfile(store)); string(got) != string(want) {
		t.Fatalf("the store got bytes that were not checked:\n%s", got)
	}
}

// The signature leaves out a phase it does not know, so equal signatures do not
// make an invalid profile the same as the store's.
func TestStoreRemoveStray_KeepsAnInvalidProfile(t *testing.T) {
	for _, storeHasOne := range []bool{true, false} {
		p, store := strayProject(t)
		writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
		if storeHasOne {
			writeStrayProfile(t, store, "go test ./...", "2026-12-18T10:00:00Z")
		}
		file := filepath.Join(p.code, filepath.FromSlash(guardprofile.RelPath))
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		extra := strings.Replace(string(data), "guards:\n", "guards:\n    completions:\n        - name: extra\n          cmd: make extra\n", 1)
		if err := os.WriteFile(file, []byte(extra), 0o644); err != nil {
			t.Fatal(err)
		}
		if out := strayRefused(t, p.code); !strings.Contains(out, "completions") {
			t.Errorf("the reason does not name the phase:\n%s", out)
		}
	}
}

// The collector was started with another path to the same checkout.
func TestStoreRemoveStray_KeepsAFolderALinkedCollectorUses(t *testing.T) {
	p, _ := strayProject(t)
	strayLiveProcs = realStrayLiveProcs // strayProject's cleanup restores it
	const pid = 4000001
	saved := doctorInspectOpts
	t.Cleanup(func() { doctorInspectOpts = saved })
	doctorInspectOpts = func() bgproc.Options {
		return bgproc.Options{Lister: procsweep.ListerFunc(func(context.Context) ([]procsweep.RawProc, error) {
			return []procsweep.RawProc{{PID: pid, PPID: 1, Command: "wipnote otel-collect --shared --project-dir /alias/repo --listen 127.0.0.1:0"}}, nil
		})}
	}
	strayFiles(t, p.code, "logs/a.log")
	lease := filepath.Join(p.code, ".wipnote", "otel-collector.lease.pid")
	if err := os.WriteFile(lease, []byte(`{"pid":4000001,"port":4318}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := strayRefused(t, p.code); !strings.Contains(out, "pid 4000001") {
		t.Errorf("the reason does not name the process:\n%s", out)
	}
}

// Git variables that name another checkout must not change which repo is read
// or committed to.
func TestStoreRemoveStray_IgnoresAnInheritedGitDir(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	extGit(t, p.code, "add", "-f", guardprofile.RelPath)
	extGit(t, p.code, "commit", "-q", "-m", "add the profile")
	other := filepath.Join(p.base, "other")
	otherTree := filepath.Join(p.base, "other-tree")
	extGit(t, p.base, "init", "-q", other)
	extGit(t, other, "commit", "-q", "--allow-empty", "-m", "first")
	extGit(t, other, "worktree", "add", "-q", otherTree, "-b", "side")
	strayFiles(t, otherTree, "logs/a.log")
	otherHead := extGit(t, other, "rev-parse", "HEAD")

	var out string
	t.Run("apply", func(t *testing.T) {
		t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
		t.Setenv("GIT_WORK_TREE", other)
		var err error
		if out, err = runCLI(t, "store", "remove-stray", "--apply", p.code); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
	if !strings.Contains(out, "git -C "+p.code+" commit") {
		t.Errorf("the tracked profile is not reported:\n%s", out)
	}
	if strings.Contains(out, otherTree) {
		t.Errorf("another repo's worktree is suggested:\n%s", out)
	}
	if got := extGit(t, other, "rev-parse", "HEAD"); got != otherHead {
		t.Error("the profile was committed to the other repo")
	}
	if dirty := extGit(t, store, "status", "--porcelain", "--", guardprofile.RelPath); dirty != "" {
		t.Errorf("the profile is not committed in the store: %s", dirty)
	}
}

// A staged profile whose file is gone is the user's only copy of that edit.
func TestStoreRemoveStray_KeepsAStagedProfileOfTheStore(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	writeStrayProfile(t, store, "make staged", "")
	if _, err := paths.GitOutput(store, "add", "--", guardprofile.RelPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(strayStoreProfile(store)); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "store", "remove-stray", "--apply", p.code); err == nil || !strings.Contains(err.Error()+out, "uncommitted change") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if staged, _ := paths.GitOutput(store, "show", ":"+guardprofile.RelPath); !strings.Contains(staged, "make staged") {
		t.Fatalf("the staged profile is lost:\n%s", staged)
	}
	if _, err := os.Stat(strayStoreProfile(p.code)); err != nil {
		t.Fatalf("the folder did not go back: %v", err)
	}
}

// Removing the store's profile on purpose, but not committing that yet, must not
// be undone by the stray copy.
func TestStoreRemoveStray_KeepsAStagedRemovalOfTheProfile(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	writeStrayProfile(t, store, "make old", "")
	for _, args := range [][]string{
		{"add", "--", guardprofile.RelPath},
		{"commit", "--quiet", "--no-verify", "-m", "profile", "--", guardprofile.RelPath},
		{"rm", "--quiet", "--", guardprofile.RelPath},
	} {
		if _, err := paths.GitOutput(store, args...); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := runCLI(t, "store", "remove-stray", "--apply", p.code); err == nil || !strings.Contains(err.Error()+out, "uncommitted change") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if _, err := os.Stat(strayStoreProfile(store)); !os.IsNotExist(err) {
		t.Fatalf("the removed profile came back: %v", err)
	}
}
