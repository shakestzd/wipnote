package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFirst makes another program write just before each of wipnote's swaps.
func writeFirst(t *testing.T, contents ...string) {
	t.Helper()
	original := exchange
	t.Cleanup(func() { exchange = original })
	exchange = func(dir *os.Root, tmp, name string) error {
		if len(contents) > 0 {
			writeAsOther(t, dir, name, contents[0])
			contents = contents[1:]
		}
		return original(dir, tmp, name)
	}
}

// writeAsOther replaces the file by rename, as editors and Claude Code do.
func writeAsOther(t *testing.T, dir *os.Root, name, content string) {
	t.Helper()
	if err := errors.Join(dir.WriteFile("theirs", []byte(content), 0o600), dir.Rename("theirs", name)); err != nil {
		t.Fatal(err)
	}
}

func onlyFile(t *testing.T, path, want string) {
	t.Helper()
	if got := readFile(t, path); got != want {
		t.Errorf("content %q, want %q", got, want)
	}
	if names, _ := os.ReadDir(filepath.Dir(path)); len(names) != 1 {
		t.Errorf("left files behind: %v", names)
	}
}

func TestReplaceKeepsAnEditMadeJustBeforeTheSwap(t *testing.T) {
	path := fixture(t, t.TempDir(), "settings", "live")
	writeFirst(t, "theirs")
	err := place{filepath.Dir(path)}.replace("settings", []byte("live"), []byte("ours"))
	if !errors.Is(err, errChanged) {
		t.Errorf("the edit was not reported: %v", err)
	}
	onlyFile(t, path, "theirs")
}

func TestReplaceKeepsASecondEditInItsOwnFile(t *testing.T) {
	path := fixture(t, t.TempDir(), "settings", "live")
	writeFirst(t, "first", "second")
	err := place{filepath.Dir(path)}.replace("settings", []byte("live"), []byte("ours"))
	if err == nil {
		t.Fatal("two edits were not reported")
	}
	names, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".wipnote-config-*"))
	if len(names) != 1 || readFile(t, names[0]) != "second" || !strings.Contains(err.Error(), filepath.Base(names[0])) {
		t.Errorf("the second edit is lost: %v %v", names, err)
	}
}

func TestDeleteKeepsAnEditMadeJustBefore(t *testing.T) {
	path := fixture(t, t.TempDir(), "rule", "live")
	original := moveFile
	t.Cleanup(func() { moveFile = original })
	moveFile = func(dir *os.Root, name, aside string) error {
		writeAsOther(t, dir, name, "theirs")
		return original(dir, name, aside)
	}
	if err := (place{filepath.Dir(path)}).remove("rule", []byte("live")); !errors.Is(err, errChanged) {
		t.Errorf("the edit was not reported: %v", err)
	}
	onlyFile(t, path, "theirs")
}

func TestStaleContentIsNeverWritten(t *testing.T) {
	path := fixture(t, t.TempDir(), "file", "new")
	p := place{filepath.Dir(path)}
	for name, err := range map[string]error{
		"replace": p.replace("file", []byte("old"), []byte("ours")),
		"delete":  p.remove("file", []byte("old")),
		"create":  p.create("file", []byte("ours"), privateMode),
	} {
		if err == nil {
			t.Errorf("%s ignored the newer content", name)
		}
	}
	onlyFile(t, path, "new")
}

func TestReplaceKeepsTheMode(t *testing.T) {
	path := fixture(t, t.TempDir(), "run.sh", "old")
	if err := os.Chmod(path, 0o751); err != nil {
		t.Fatal(err)
	}
	if err := (place{filepath.Dir(path)}).replace("run.sh", []byte("old"), []byte("new")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o751 {
		t.Error("mode changed", info.Mode(), err)
	}
}

func TestPlaceRefusesLinksAtEveryLevel(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "real/deep/file", "content")
	for link, target := range map[string]string{"dir": "real", "real/deepdir": "deep", "real/deep/link": "file"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	p := place{root}
	for _, rel := range []string{"dir/deep/file", "real/deepdir/file", "real/deep/link", "../" + filepath.Base(root) + "/real/deep/file"} {
		if _, err := p.read(rel); err == nil {
			t.Errorf("read %s", rel)
		}
		if err := p.create(rel+"/new", nil, privateMode); err == nil {
			t.Errorf("wrote below %s", rel)
		}
	}
	if got, err := p.read("real/deep/file"); err != nil || string(got) != "content" {
		t.Error("plain file", err)
	}
}
