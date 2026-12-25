package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/shakestzd/wipnote/core/guardprofile"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/bgproc"
)

// strayProject is a repo served by an app-owned store, with HOME in scratch
// space and no live background process.
func strayProject(t *testing.T) (p externalProject, store string) {
	t.Helper()
	p = newExternalProject(t)
	store, _, err := paths.CreateExternalStore(p.code, paths.OriginInit, seedStore)
	if err != nil {
		t.Fatal(err)
	}
	stubStrayProcs(t, nil, nil)
	return p, store
}

func stubStrayProcs(t *testing.T, live []bgproc.Proc, err error) {
	t.Helper()
	saved := strayLiveProcs
	strayLiveProcs = func(string) ([]bgproc.Proc, error) { return live, err }
	t.Cleanup(func() { strayLiveProcs = saved })
}

// strayFiles writes files under root/.wipnote; a name ending in / is a folder.
func strayFiles(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, n := range names {
		full := filepath.Join(root, ".wipnote", filepath.FromSlash(n))
		if strings.HasSuffix(n, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// writeStrayProfile writes an approved guard profile with one guard under root.
func writeStrayProfile(t *testing.T, root, cmd, approvedAt string) {
	t.Helper()
	p := &guardprofile.Profile{Guards: map[string][]guardprofile.Guard{
		guardprofile.PhaseQuality: {{Name: "test", Cmd: cmd}},
	}}
	p.Approved = guardprofile.Approval{Signature: guardprofile.Signature(p), By: "t", At: approvedAt}
	data, err := yaml.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, filepath.FromSlash(guardprofile.RelPath))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func strayExists(root string) bool {
	_, err := os.Lstat(filepath.Join(root, ".wipnote"))
	return err == nil
}

// The folder of the field report: runtime files a session left behind.
var strayRuntimeSample = []string{"logs/a.log", "sessions/s1/events.ndjson", "otel-collector.lease.pid", "otel-collector.lock", ".gitignore"}

func TestStoreRemoveStray_DryRunListsAndChangesNothing(t *testing.T) {
	p, store := strayProject(t)
	strayFiles(t, p.code, strayRuntimeSample...)

	out, err := runCLI(t, "store", "remove-stray")
	if err != nil {
		t.Fatalf("dry run failed: %v\n%s", err, out)
	}
	for _, want := range []string{"runtime        logs", "runtime        sessions", "runtime        otel-collector.lock",
		filepath.Join(store, ".wipnote"), "Dry run: would move", "--apply"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run output lacks %q:\n%s", want, out)
		}
	}
	if !strayExists(p.code) {
		t.Fatal("a dry run moved the folder")
	}
}

func TestStoreRemoveStray_ApplyArchivesAndTheStoreServes(t *testing.T) {
	p, store := strayProject(t)
	strayFiles(t, p.code, strayRuntimeSample...)
	// Since bug-3b6dcfb8 a .wipnote/ with no store content is not a store, so
	// the app-owned store serves the project before the folder goes too.
	if owner := paths.StoreOwnerFor(p.code); owner != store {
		t.Fatalf("before: store owner = %s, want %s", owner, store)
	}

	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err != nil {
		t.Fatalf("apply failed: %v\n%s", err, out)
	}
	if strayExists(p.code) {
		t.Fatal("the folder is still there")
	}
	if owner := paths.StoreOwnerFor(p.code); owner != store {
		t.Fatalf("after: store owner = %s, want %s", owner, store)
	}
	// Nothing is lost: the whole folder is in the store, where git ignores it.
	kept, _ := filepath.Glob(filepath.Join(store, ".wipnote", "archive", "stray", "*", ".wipnote", "otel-collector.lock"))
	if len(kept) != 1 || !strings.Contains(out, filepath.Dir(kept[0])) {
		t.Fatalf("archived copy = %v, output:\n%s", kept, out)
	}
	if st := extGit(t, store, "status", "--porcelain", "--untracked-files=all"); strings.Contains(st, "stray") {
		t.Fatalf("git would commit the archived folder: %s", st)
	}
	if !strings.Contains(out, "wipnote now reads "+filepath.Join(store, ".wipnote")) {
		t.Errorf("output does not name the store now read:\n%s", out)
	}
	if strings.Contains(out, "git -C") {
		t.Errorf("output asks for a commit with nothing tracked:\n%s", out)
	}
}

func TestStoreRemoveStray_NoFolderIsNotAnError(t *testing.T) {
	strayProject(t)
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err != nil || !strings.Contains(out, "Nothing to remove") {
		t.Fatalf("err=%v out=%s", err, out)
	}
}

func TestStoreRemoveStray_KeepsAFolderItCannotName(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		want  string
	}{
		"work-item folder": {[]string{"logs/a.log", "features/"}, "store content (features)"},
		"stylesheet":       {[]string{"styles.css"}, "store content (styles.css)"},
		"unknown file":     {[]string{"logs/a.log", "notes.txt"}, "does not know (notes.txt)"},
		"scratch drafts":   {[]string{"scratch/draft.md"}, "does not know (scratch)"},
		"local config":     {[]string{"config.local.json"}, "does not know (config.local.json)"},
		"migration data":   {[]string{"migrations/001.done", "migrations/keep.sql"}, "does not know (migrations)"},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := strayProject(t)
			strayFiles(t, p.code, tc.files...)
			out, err := runCLI(t, "store", "remove-stray", "--apply")
			if err == nil || !strings.Contains(out, tc.want) {
				t.Fatalf("want a refusal naming %q; err=%v\n%s", tc.want, err, out)
			}
			if !strayExists(p.code) {
				t.Fatal("the folder was deleted")
			}
		})
	}
}

func TestStoreRemoveStray_MigrationMarkersAreRuntime(t *testing.T) {
	p, _ := strayProject(t)
	strayFiles(t, p.code, "migrations/001.done")
	if out, err := runCLI(t, "store", "remove-stray", "--apply"); err != nil || strayExists(p.code) {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

func TestStoreRemoveStray_KeepsALinkedEntry(t *testing.T) {
	p, _ := strayProject(t)
	strayFiles(t, p.code, "logs/a.log")
	target := filepath.Join(p.base, "elsewhere")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(p.code, ".wipnote", "sessions")); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strings.Contains(out, "does not know (sessions)") || !strayExists(p.code) {
		t.Fatalf("a linked entry did not stop the removal; err=%v\n%s", err, out)
	}
}

func TestStoreRemoveStray_NeedsAnAppOwnedStore(t *testing.T) {
	p := newExternalProject(t)
	stubStrayProcs(t, nil, nil)
	strayFiles(t, p.code, "logs/a.log")
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strings.Contains(err.Error(), "no app-owned store serves") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if !strayExists(p.code) {
		t.Fatal("the folder was deleted with no app-owned store to fall back on")
	}
}

func TestStoreRemoveStray_NeverTouchesTheAppHomeOrAStore(t *testing.T) {
	p, store := strayProject(t)
	home := filepath.Join(p.base, "home")
	for _, dir := range []string{home, filepath.Join(home, ".wipnote"), store} {
		out, err := runCLI(t, "store", "remove-stray", "--apply", dir)
		if err == nil {
			t.Fatalf("%s: no refusal\n%s", dir, out)
		}
	}
	for _, keep := range []string{filepath.Join(home, ".wipnote", "projects"), filepath.Join(store, ".wipnote", "features")} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("%s is gone: %v", keep, err)
		}
	}
}

func TestStoreRemoveStray_ALinkIsNotAFolder(t *testing.T) {
	p, store := strayProject(t)
	if err := os.Symlink(filepath.Join(store, ".wipnote"), filepath.Join(p.code, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strings.Contains(err.Error(), "is not a folder") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if _, serr := os.Stat(filepath.Join(store, ".wipnote", "features")); serr != nil {
		t.Fatalf("the store behind the link was touched: %v", serr)
	}
}

func TestStoreRemoveStray_LiveProcessKeepsTheFolder(t *testing.T) {
	p, _ := strayProject(t)
	strayFiles(t, p.code, strayRuntimeSample...)
	stubStrayProcs(t, []bgproc.Proc{{Kind: bgproc.KindSharedCollector, PID: 4242, Source: "otel-collector.lease.pid"}}, nil)
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strings.Contains(out, "pid 4242") || !strings.Contains(out, "End the sessions") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if !strayExists(p.code) {
		t.Fatal("the folder was deleted under a live process")
	}

	stubStrayProcs(t, nil, errors.New("ps failed"))
	if out, err = runCLI(t, "store", "remove-stray", "--apply"); err == nil || !strayExists(p.code) {
		t.Fatalf("an unreadable process list did not stop the removal; err=%v\n%s", err, out)
	}
}

func strayStoreProfile(store string) string {
	return filepath.Join(store, filepath.FromSlash(guardprofile.RelPath))
}

// Two approvals of the same guards differ only in who approved and when.
func TestStoreRemoveStray_SameGuardsAsTheStore(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	writeStrayProfile(t, store, "go test ./...", "2026-12-17T09:00:00Z")
	before, _ := os.ReadFile(strayStoreProfile(store))
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err != nil || strayExists(p.code) || !strings.Contains(out, "same guards as the store's") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if after, _ := os.ReadFile(strayStoreProfile(store)); string(after) != string(before) {
		t.Fatal("the store's profile changed")
	}
}

func TestStoreRemoveStray_MovesTheProfileToAStoreWithNone(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	want, _ := os.ReadFile(filepath.Join(p.code, filepath.FromSlash(guardprofile.RelPath)))

	out, err := runCLI(t, "store", "remove-stray")
	if err != nil || !strings.Contains(out, "it is copied to") {
		t.Fatalf("dry run: err=%v\n%s", err, out)
	}
	if _, serr := os.Stat(strayStoreProfile(store)); serr == nil {
		t.Fatal("a dry run copied the profile")
	}

	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "t")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "t@example.invalid")
	}
	out, err = runCLI(t, "store", "remove-stray", "--apply")
	if err != nil || strayExists(p.code) {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if got, _ := os.ReadFile(strayStoreProfile(store)); string(got) != string(want) {
		t.Fatalf("the store's profile is not the folder's:\n%s", got)
	}
	if moved, _ := guardprofile.Load(store); !guardprofile.IsApproved(moved) {
		t.Fatal("the moved profile lost its approval")
	}
	if strings.Contains(out, "warning:") {
		t.Fatalf("the store commit failed:\n%s", out)
	}
	if dirty := extGit(t, store, "status", "--porcelain", "--", guardprofile.RelPath); dirty != "" {
		t.Fatalf("the profile is not committed in the store: %s", dirty)
	}
}

func TestStoreRemoveStray_KeepsAProfileThatDiffers(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	writeStrayProfile(t, store, "make test", "2026-12-17T09:00:00Z")
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strayExists(p.code) || !strings.Contains(out, "differs from the store's") {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

func TestStoreRemoveStray_KeepsAnApprovalTheStoreLacks(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	writeStrayProfile(t, store, "go test ./...", "")
	file := strayStoreProfile(store)
	data, _ := os.ReadFile(file)
	unsigned := strings.Split(string(data), "approved:")[0]
	if err := os.WriteFile(file, []byte(unsigned), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strayExists(p.code) || !strings.Contains(out, "is approved and the store's copy") {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

func TestStoreRemoveStray_KeepsAProfileItCannotRead(t *testing.T) {
	p, _ := strayProject(t)
	strayFiles(t, p.code, "logs/a.log")
	file := filepath.Join(p.code, filepath.FromSlash(guardprofile.RelPath))
	if err := os.WriteFile(file, []byte("guards: [not: a map\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strayExists(p.code) || !strings.Contains(out, "Its guard profile cannot be used") {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

// The field report's case: the profile was committed in the repo.
func TestStoreRemoveStray_TrackedFilesAreLeftForTheOwnerToCommit(t *testing.T) {
	p, store := strayProject(t)
	writeStrayProfile(t, p.code, "go test ./...", "2026-12-18T10:00:00Z")
	writeStrayProfile(t, store, "go test ./...", "2026-12-17T09:00:00Z")
	extGit(t, p.code, "add", "-f", guardprofile.RelPath)
	extGit(t, p.code, "commit", "-q", "-m", "chore(wipnote): approve project guard profile")
	head := extGit(t, p.code, "rev-parse", "HEAD")
	strayFiles(t, p.code, "logs/a.log")

	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err != nil || strayExists(p.code) {
		t.Fatalf("err=%v\n%s", err, out)
	}
	for _, want := range []string{"Tracked by git:   1 file(s)", "git -C " + p.code + " commit", "-- .wipnote"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if got := extGit(t, p.code, "rev-parse", "HEAD"); got != head {
		t.Fatal("the command committed in the project's repo")
	}
	if st := extGit(t, p.code, "status", "--porcelain"); !strings.Contains(st, "D .wipnote/guard-profile.yaml") {
		t.Fatalf("git status does not show the deletion: %q", st)
	}
}

func TestStoreRemoveStray_WorktreeHasItsOwnFolder(t *testing.T) {
	p, store := strayProject(t)
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", wt, "-b", "side")
	strayFiles(t, p.code, "logs/a.log")
	strayFiles(t, wt, "logs/b.log")

	t.Chdir(wt)
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err != nil || strayExists(wt) {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if !strayExists(p.code) {
		t.Fatal("the main checkout's folder was deleted from the worktree")
	}
	if !strings.Contains(out, "Another worktree has the folder too: wipnote store remove-stray "+p.code) {
		t.Errorf("output does not name the main checkout:\n%s", out)
	}

	// From the worktree, a folder argument reaches the main checkout.
	if out, err = runCLI(t, "store", "remove-stray", "--apply", p.code); err != nil || strayExists(p.code) {
		t.Fatalf("err=%v\n%s", err, out)
	}
	if owner := paths.StoreOwnerFor(wt); owner != store {
		t.Fatalf("worktree store owner = %s, want %s", owner, store)
	}
}

// A worktree's runtime-only folder stays when the repo keeps a real in-repo
// store in its main checkout: no app-owned store serves that repo.
func TestStoreRemoveStray_WorktreeOfAnInRepoStoreProject(t *testing.T) {
	p, _ := strayProject(t)
	wt := filepath.Join(p.base, "wt")
	extGit(t, p.code, "worktree", "add", "-q", wt, "-b", "side")
	strayFiles(t, p.code, "features/", "styles.css")
	strayFiles(t, wt, "logs/b.log")
	t.Chdir(wt)
	out, err := runCLI(t, "store", "remove-stray", "--apply")
	if err == nil || !strings.Contains(err.Error(), "keeps its store in") || !strayExists(wt) {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

// The nearest store wins, so a folder below one is not the app-owned store's.
func TestStoreRemoveStray_KeepsAFolderBelowANearerStore(t *testing.T) {
	p, _ := strayProject(t)
	pkg := filepath.Join(p.code, "pkg")
	sub := filepath.Join(pkg, "sub")
	strayFiles(t, pkg, "features/")
	strayFiles(t, sub, "logs/a.log")
	out, err := runCLI(t, "store", "remove-stray", "--apply", sub)
	if err == nil || !strings.Contains(err.Error(), "keeps its store in") || !strayExists(sub) {
		t.Fatalf("err=%v\n%s", err, out)
	}
}
