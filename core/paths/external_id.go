package paths

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// storeIDConfigKey is the key in a project repo's local git config that names
// the project's store. Git never commits or pushes that file, and every linked
// worktree reads it, so the id follows the repo when its folder moves.
const storeIDConfigKey = "wipnote.storeId"

// newStoreID mints a random store id. The id names the store itself, where the
// shadow root's folder name only encodes the path the project had (feat-0c25536f).
func newStoreID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic("wipnote: no random source for a store id: " + err.Error())
	}
	return "st-" + hex.EncodeToString(b)
}

// StoreID is the id of the shadow root owner, or "" when it has none yet or
// owner is no shadow root.
func StoreID(owner string) string {
	pf, _ := readProjectFile(owner)
	return pf.StoreID
}

// RepoStoreID is the store id recorded in the local git config of dir's repo,
// or "" outside a repo and when none is recorded.
func RepoStoreID(dir string) string {
	s, ok := scopeOf(dir)
	if !ok {
		return ""
	}
	id, _ := gitOutput(s.MainRoot, "config", "--local", "--get", storeIDConfigKey)
	return id
}

// EnsureStoreID gives the shadow root owner an id when it has none, and
// records the id in the code root's local git config when that is a repo. A
// store made before ids existed gets one here. Nothing is written when both
// are already in place.
func EnsureStoreID(owner string) (string, error) {
	pf, ok := readProjectFile(owner)
	if !ok {
		return "", nil
	}
	if pf.StoreID == "" {
		pf.StoreID = newStoreID()
		if err := commitProjectFile(owner, pf, "Give the store an id"); err != nil {
			return "", err
		}
	}
	recordRepoStoreID(pf.CodeRoot, pf.StoreID)
	return pf.StoreID, nil
}

// recordRepoStoreID writes id to the local git config of the repo at code. It
// is best effort: a folder outside git has nowhere to keep the id, and wipnote
// never writes a file into a project.
func recordRepoStoreID(code, id string) {
	s, ok := scopeOf(code)
	if !ok || id == "" {
		return
	}
	if cur, _ := gitOutput(s.MainRoot, "config", "--local", "--get", storeIDConfigKey); cur == id {
		return
	}
	_, _ = gitOutput(s.MainRoot, "config", "--local", storeIDConfigKey, id)
}

// commitProjectFile writes pf to the shadow root and commits it in the store's
// own repo.
func commitProjectFile(root string, pf projectFile, msg string) error {
	if err := writeProjectFile(root, pf); err != nil {
		return err
	}
	if _, err := gitOutput(root, "add", "--", ProjectFileName); err != nil {
		return err
	}
	_, err := gitOutput(root, "commit", "--quiet", "--no-verify", "-m", msg, "--", ProjectFileName)
	return err
}

// StoreInfo describes one shadow root under ProjectsDir.
type StoreInfo struct {
	Root     string
	ID       string
	CodeRoot string
	Orphaned bool // the code root is no longer a folder
}

// ListStores returns every shadow root under ProjectsDir.
func ListStores() []StoreInfo {
	entries, err := os.ReadDir(ProjectsDir())
	if err != nil {
		return nil
	}
	var out []StoreInfo
	for _, e := range entries {
		root := filepath.Join(ProjectsDir(), e.Name())
		if pf, ok := readProjectFile(root); ok && hasStoreAt(root) {
			out = append(out, StoreInfo{Root: root, ID: pf.StoreID, CodeRoot: pf.CodeRoot, Orphaned: !isDir(pf.CodeRoot)})
		}
	}
	return out
}

// FindStore returns the shadow root that ref names: a store id, the path a
// project used to have, or the shadow root's own path.
func FindStore(ref string) (StoreInfo, bool) {
	if ref == "" {
		return StoreInfo{}, false
	}
	clean := filepath.Clean(ref)
	for _, s := range ListStores() {
		if (s.ID != "" && s.ID == ref) || s.Root == clean || filepath.Clean(s.CodeRoot) == clean {
			return s, true
		}
	}
	return StoreInfo{}, false
}

// MovedProjectStore is the store of the repo at dir when the repo's folder
// moved: the repo's git config names a store whose recorded code root is gone,
// and no store serves dir. A store whose code root still exists belongs to
// that folder, so a copied repo never takes it.
func MovedProjectStore(dir string) (StoreInfo, bool) {
	id := RepoStoreID(dir)
	if id == "" || StoreOwnerFor(dir) != "" {
		return StoreInfo{}, false
	}
	s, ok := FindStore(id)
	if !ok || !s.Orphaned {
		return StoreInfo{}, false
	}
	return s, true
}

// AdoptStore re-keys the shadow root old to the project at dir: it rewrites
// code_root, renames the root to the folder name dir's path encodes, and
// records the id in dir's repo. dir must have no store of its own, since two
// stores cannot serve one project.
func AdoptStore(old, dir string) (string, error) {
	pf, ok := readProjectFile(old)
	if !ok || !hasStoreAt(old) {
		return "", fmt.Errorf("%s is not a wipnote store", old)
	}
	key := realDir(dir)
	if s, inRepo := scopeOf(dir); inRepo {
		key = s.MainRoot
	}
	if realDir(pf.CodeRoot) == key {
		return old, nil
	}
	if isDir(pf.CodeRoot) {
		return "", fmt.Errorf("store %s still serves %s, which exists; a store serves one project", old, pf.CodeRoot)
	}
	if inAppHome(key) || IsHomeDir(key) {
		return "", fmt.Errorf("%s cannot be a project", key)
	}
	if owner := StoreOwnerFor(key); owner != "" {
		return "", fmt.Errorf("%s already has a store at %s; remove that store first if it holds nothing you need", key, filepath.Join(owner, ".wipnote"))
	}
	root := ShadowRootFor(key)
	if _, err := os.Lstat(root); err == nil {
		return "", fmt.Errorf("%s is in the way; remove it first", root)
	}
	if pf.StoreID == "" {
		pf.StoreID = newStoreID()
	}
	pf.CodeRoot = key
	if err := commitProjectFile(old, pf, "Re-key the store to "+key); err != nil {
		return "", err
	}
	if err := os.Rename(old, root); err != nil {
		return "", err
	}
	recordRepoStoreID(key, pf.StoreID)
	return root, nil
}
