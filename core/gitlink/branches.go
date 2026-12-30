package gitlink

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/slug"
)

// FileName is the store file that maps branches to work items.
const FileName = "git-branches.json"

// OnCommit, when set, commits the changed record to the store's history.
// cmd/wipnote sets it, because core may not import internal/commitqueue.
var OnCommit func(wipnoteDir, relPath string)

// Branch says which item a branch belongs to.
type Branch struct {
	Name    string `json:"name"`
	ItemID  string `json:"item_id"`
	BaseSHA string `json:"base_sha"`
	// Tip is the last commit seen on the branch. It keeps the item's commits
	// findable after the branch is deleted.
	Tip string `json:"tip,omitempty"`
	// Landed is set once the branch's work was found on the default branch.
	Landed bool `json:"landed,omitempty"`
}

// Branches returns every recorded branch of the store at owner.
func Branches(owner string) ([]Branch, error) {
	data, err := os.ReadFile(filepath.Join(owner, ".wipnote", FileName))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Branch
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("read %s: %w", FileName, err)
	}
	return all, nil
}

// ForItem returns every branch recorded for itemID.
func ForItem(owner, itemID string) []Branch {
	all, _ := Branches(owner)
	var mine []Branch
	for _, b := range all {
		if b.ItemID == itemID {
			mine = append(mine, b)
		}
	}
	return mine
}

// ItemOf returns the item that branch belongs to, or "".
func ItemOf(owner, branch string) string {
	all, _ := Branches(owner)
	if i := indexOf(all, branch); i >= 0 {
		return all[i].ItemID
	}
	return ""
}

func indexOf(all []Branch, name string) int {
	return slices.IndexFunc(all, func(b Branch) bool { return b.Name == name })
}

// update changes the record under a lock that also excludes other processes.
// fn returns false to write nothing.
func update(owner string, fn func(*[]Branch) bool) error {
	wipnoteDir := filepath.Join(owner, ".wipnote")
	path := filepath.Join(wipnoteDir, FileName)
	wrote := false
	err := rewrite(owner, path, func(all *[]Branch) bool {
		wrote = fn(all)
		return wrote
	})
	if err != nil || !wrote || OnCommit == nil {
		return err
	}
	OnCommit(wipnoteDir, filepath.Join(".wipnote", FileName))
	return nil
}

func rewrite(owner, path string, fn func(*[]Branch) bool) error {
	release, err := filelock.GuardStrict(path)
	if err != nil {
		return err
	}
	defer release()
	all, err := Branches(owner)
	if err != nil || !fn(&all) {
		return err
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return filelock.WriteFileAtomic(path, append(data, '\n'), 0o644)
}

// Save replaces the record prev with next. A record that changed since prev
// was read stays as it is, so a slow reader never undoes a newer one.
func Save(owner string, prev, next Branch) error {
	if prev == next {
		return nil
	}
	return update(owner, func(all *[]Branch) bool {
		i := slices.Index(*all, prev)
		if i < 0 {
			return false
		}
		(*all)[i] = next
		return true
	})
}

// SawCommit records that sha was made on branch, so the item's work can still
// be found when the branch is gone before the next look at git. Of two calls at
// once the later may hold the older commit, so the branch itself decides.
func SawCommit(owner, branch, sha string) error {
	if ItemOf(owner, branch) == "" {
		return nil
	}
	return update(owner, func(all *[]Branch) bool {
		i := indexOf(*all, branch)
		if i < 0 {
			return false
		}
		if tip := localTip(paths.CodeRoot(owner), branch); tip != "" {
			sha = tip
		}
		(*all)[i].Tip, (*all)[i].Landed = sha, false
		return true
	})
}

// Forget drops the record of a branch that a failed start took back.
func Forget(owner, branch string) error {
	if ItemOf(owner, branch) == "" {
		return nil
	}
	return update(owner, func(all *[]Branch) bool {
		*all = slices.DeleteFunc(*all, func(b Branch) bool { return b.Name == branch })
		return true
	})
}

// BranchName is the branch to use for itemID: withID where ids may appear in
// git, else a name made from the item's title and recorded in the store. A
// recorded item keeps its name. base is what the branch is cut from.
func BranchName(repoRoot, itemID, kind, withID, base string) (string, error) {
	owner, code := paths.Roots(repoRoot)
	if IDsAllowed(owner) {
		return withID, nil
	}
	return reserve(owner, code, itemID, kind, withID, base)
}

// NewBranch records a further branch for itemID and returns its name, for a
// caller that never shares one, such as a second worker on the same item.
func NewBranch(repoRoot, itemID, kind, base string) (string, error) {
	owner, code := paths.Roots(repoRoot)
	return reserve(owner, code, itemID, kind, "", base)
}

// Adopt records a branch made outside wipnote as itemID's and returns the item
// that owns it, as found under the lock: a branch that is recorded already
// keeps its item, and the caller must go on with that one. Without an itemID
// it only looks, and "" means that no item owns the branch.
func Adopt(owner, branch, itemID string) (string, error) {
	b := Branch{Name: branch, ItemID: itemID}
	if itemID != "" {
		b.BaseSHA = forkPoint(paths.CodeRoot(owner), branch)
	}
	err := update(owner, func(all *[]Branch) bool {
		if i := indexOf(*all, branch); i >= 0 {
			b = (*all)[i]
			return false
		}
		if itemID == "" {
			return false
		}
		*all = append(*all, b)
		return true
	})
	if err != nil {
		return "", fmt.Errorf("record the item of branch %s: %w", branch, err)
	}
	return b.ItemID, nil
}

// Assign records branch as itemID's, also when it is recorded for another item.
// It returns the item that the record had, or "". An itemID that owner's store
// does not hold is an error.
func Assign(owner, branch, itemID string) (replaced string, err error) {
	id := ItemIDIn(owner, itemID)
	if id == "" || !strings.EqualFold(id, itemID) {
		return "", fmt.Errorf("the store has no work item %q", itemID)
	}
	err = update(owner, func(all *[]Branch) bool {
		i := indexOf(*all, branch)
		if i < 0 {
			*all = append(*all, Branch{Name: branch, BaseSHA: forkPoint(paths.CodeRoot(owner), branch)})
			i = len(*all) - 1
		}
		replaced, (*all)[i].ItemID = (*all)[i].ItemID, id
		return replaced != id
	})
	if err != nil {
		return "", fmt.Errorf("record the item of branch %s: %w", branch, err)
	}
	return replaced, nil
}

// reserve picks and records a branch in one step under the lock. With a withID
// it first looks for the branch the item has: the recorded one, or one named
// withID from before this rule, which may hold pushed work.
func reserve(owner, code, itemID, kind, withID, base string) (string, error) {
	sha, err := git(code, "rev-parse", "--verify", "-q", base+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("record branch for %s: %q is not a commit", itemID, base)
	}
	b := Branch{ItemID: itemID, BaseSHA: sha}
	err = update(owner, func(all *[]Branch) bool {
		if withID != "" {
			i := slices.IndexFunc(*all, func(o Branch) bool {
				return o.ItemID == itemID && (o.Name == withID || strings.HasPrefix(o.Name, kind+"/"))
			})
			if i >= 0 {
				b.Name = (*all)[i].Name
				if (*all)[i].Tip != "" || refExists(code, b.Name) || (*all)[i] == b {
					return false
				}
				(*all)[i] = b // the branch was never made, so its base moves
				return true
			}
			if refExists(code, withID) {
				b.Name, b.BaseSHA = withID, forkPoint(code, withID)
				*all = append(*all, b)
				return true
			}
		}
		stem := kind + "/" + titleSlug(owner, itemID)
		b.Name = stem
		for n := 2; indexOf(*all, b.Name) >= 0 || refExists(code, b.Name); n++ {
			b.Name = stem + "-" + strconv.Itoa(n)
		}
		*all = append(*all, b)
		return true
	})
	if err != nil {
		return "", fmt.Errorf("record branch for %s: %w", itemID, err)
	}
	return b.Name, nil
}

// forkPoint is where branch left the default branch, or "".
func forkPoint(repoRoot, branch string) string {
	for _, ref := range defaultRefs(repoRoot, branch) {
		if sha, err := git(repoRoot, "merge-base", ref, tipOf(repoRoot, Branch{Name: branch})); err == nil {
			return sha
		}
	}
	return ""
}

func titleSlug(owner, itemID string) string {
	if node, err := htmlparse.ParseFile(ItemPath(owner, itemID)); err == nil {
		if s := strings.Trim(idRe.ReplaceAllString(slug.Make(node.Title, 40), ""), "-"); s != "" {
			return s
		}
	}
	return "work"
}
