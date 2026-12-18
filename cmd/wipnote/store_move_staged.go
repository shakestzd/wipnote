package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// rescueStagedVersions keeps each staged version of a store file under src
// that no file holds (feat-b153fe64; Codex review of PR 390). A user can stage
// a record and then edit it again. The index then holds content that is in
// neither HEAD nor the working tree, and the untrack's `git rm -f` drops it.
// A staged version that HEAD, the old file or the app store's copy also holds
// is kept already. The rest go to label in the rescue folder. It returns how
// many it kept.
func (r *oldStoreReconciler) rescueStagedVersions(gitTop, src, label string) (int, error) {
	rel, err := filepath.Rel(gitTop, src)
	if gitTop == "" || err != nil {
		return 0, nil
	}
	// Added and modified entries only: a staged deletion holds no content.
	out, err := storeMoveGit(gitTop, "diff", "--cached", "--name-only", "--diff-filter=AM", "-z", "HEAD", "--", rel)
	if err != nil {
		return 0, fmt.Errorf("list staged store files: %v: %s", err, strings.TrimSpace(string(out)))
	}
	kept := 0
	for _, f := range strings.FieldsFunc(string(out), func(c rune) bool { return c == 0 }) {
		below, rerr := filepath.Rel(rel, filepath.FromSlash(f))
		if rerr != nil {
			continue
		}
		staged, err := storeMoveGit(gitTop, "cat-file", "blob", ":"+f)
		if err != nil {
			return kept, fmt.Errorf("read the staged %s: %v", f, err)
		}
		if sameAsFile(staged, filepath.Join(src, below)) || sameAsFile(staged, filepath.Join(r.owner, ".wipnote", below)) {
			continue
		}
		dir, err := r.rescueDir()
		if err != nil {
			return kept, err
		}
		to := filepath.Join(dir, label, below)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return kept, err
		}
		if err := os.WriteFile(to, staged, 0o644); err != nil {
			return kept, err
		}
		kept++
	}
	return kept, nil
}

// sameAsFile reports whether the file at path holds exactly data.
func sameAsFile(data []byte, path string) bool {
	got, err := os.ReadFile(path)
	return err == nil && bytes.Equal(got, data)
}
