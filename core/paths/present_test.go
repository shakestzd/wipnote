package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPresent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "good")); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]struct{ there, fails bool }{
		"good":           {there: true},
		"none":           {},
		"none/below":     {},
		"good/none":      {},
		"dangling":       {fails: true},
		"dangling/below": {fails: true},
	} {
		there, err := Present(filepath.Join(dir, rel))
		if there != want.there || (err != nil) != want.fails {
			t.Errorf("Present(%s) = %v, %v; want %+v", rel, there, err, want)
		}
	}
}
