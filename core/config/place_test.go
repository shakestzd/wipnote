package config

import (
	"os"
	"path/filepath"
	"testing"
)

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
