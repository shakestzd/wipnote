package lane

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/models"
)

// moveRemoveFault runs where a move removes the item from its old lane, so a
// test can fail that write. Production code never sets it.
var moveRemoveFault = func() error { return nil }

// MoveItem moves itemID's lane entry, or its lane pending marker, from any
// other lane into toLaneID's lane, as a track change must. Before, the entry
// stayed in the old track's lane: `lane show` of the new track omitted it,
// `lane list` counted it under the old track, and abandon by item marked the
// old lane abandoned with its other items (feat-7e33d2ab tenth review). The
// entry moves unchanged: branch, worktree path, base, pull request, land
// stage, author runs and every flag. The worktree folder stays on disk where
// it is, even though its path names the old lane. moved reports whether any
// lane held the item outside toLaneID.
//
// It runs under the item lock, so it never races a start of the same item.
// When that lock cannot be taken, it moves nothing: with no entry or marker
// to move it returns no error, else it returns the lock error. With no git
// directory there is no item lock, and no start can take one either.
func MoveItem(repoRoot, wipnoteDir, itemID, toLaneID string) (moved bool, err error) {
	s := NewStore(wipnoteDir)
	common, ok := gitCommonDir(repoRoot)
	if !ok {
		return s.gatherItem(itemID, toLaneID)
	}
	release, lockErr := lockItemIn(common, itemID)
	if lockErr != nil {
		src, err := s.itemSources(itemID, toLaneID)
		if err == nil && len(src.lanes) == 0 {
			return false, nil
		}
		return false, errors.Join(fmt.Errorf("lane move %s: %w", itemID, lockErr), err)
	}
	defer release()
	return s.gatherItem(itemID, toLaneID)
}

// itemSources is what the lanes other than toLaneID hold for one item.
type itemSources struct {
	lanes   []string
	entry   *models.LaneItem
	pending bool
}

// itemSources reads every lane other than toLaneID that holds itemID's entry
// or pending marker, in lane id order. The first entry found is the one a
// move carries.
func (s *Store) itemSources(itemID, toLaneID string) (itemSources, error) {
	var src itemSources
	all, err := s.List()
	if err != nil {
		return src, err
	}
	for i := range all {
		l := &all[i]
		it := l.Item(itemID)
		if slugify(l.TrackID) == slugify(toLaneID) || (it == nil && !l.IsPending(itemID)) {
			continue
		}
		src.lanes = append(src.lanes, l.TrackID)
		if it != nil && src.entry == nil {
			c := *it
			src.entry = &c
		}
		src.pending = src.pending || l.IsPending(itemID)
	}
	return src, nil
}

// gatherItem moves itemID's entry or marker into toLaneID's lane. The caller
// holds the item lock. It writes the new lane first and then removes the item
// from each old lane, one record lock at a time, so a crash or a failed write
// in between leaves a copy in two lanes and never none. The next start or move
// calls gatherItem again: the copy in the target lane, the item's current
// track, wins and the others are removed.
//
// Lock order: the item lock, then one record lock at a time, never two
// together. A start takes the item lock and then a record lock inside
// Store.Update, and a no-commit start takes only a record lock, so no order
// of these can deadlock.
func (s *Store) gatherItem(itemID, toLaneID string) (bool, error) {
	src, err := s.itemSources(itemID, toLaneID)
	if err != nil || len(src.lanes) == 0 {
		return false, err
	}
	now := time.Now().UTC()
	err = s.Update(toLaneID, func(l *models.Lane) error {
		switch {
		case l.Item(itemID) != nil:
			return nil
		case src.entry != nil:
			l.ClearPending(itemID)
			l.Items = append(l.Items, *src.entry)
			l.State = models.LaneOpen
		case !l.IsPending(itemID):
			l.Pending = append(l.Pending, itemID)
		}
		l.UpdatedAt = now
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("lane move %s: write lane %s: %w", itemID, toLaneID, err)
	}
	for _, from := range src.lanes {
		if err := s.dropItem(from, itemID); err != nil {
			return false, fmt.Errorf("lane move %s: remove it from lane %s: %w; lane %s holds it too, and the next start or move of %s keeps the copy in its current track",
				itemID, from, err, toLaneID, itemID)
		}
	}
	return true, nil
}

// dropItem removes itemID's entry and pending marker from laneID under the
// record lock. A record left with no entry, no marker and no explicit open
// is deleted in that same step, as a rollback does, so an item that leaves a
// lane does not leave an empty record behind.
func (s *Store) dropItem(laneID, itemID string) error {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()
	cur, err := readFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := moveRemoveFault(); err != nil {
		return err
	}
	kept := cur.Items[:0]
	for _, it := range cur.Items {
		if it.ItemID != itemID {
			kept = append(kept, it)
		}
	}
	cur.Items = kept
	cur.ClearPending(itemID)
	if len(kept) == 0 && !cur.Explicit && len(cur.Pending) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		s.notify(path, "remove")
		return nil
	}
	cur.UpdatedAt = time.Now().UTC()
	return s.writeLocked(path, cur)
}

// gitCommonDir returns the git common dir of the repository holding dir. It
// needs no commit, since a pending marker exists only before the first one.
func gitCommonDir(dir string) (string, bool) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// lockItemIn takes itemID's strict lock in the git common dir.
func lockItemIn(gitCommon, itemID string) (release func(), err error) {
	return filelock.GuardStrict(filepath.Join(gitCommon, "wipnote-lanes", slugify(itemID)))
}
