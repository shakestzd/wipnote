// Package lane records which branch and worktree each active work item lives
// on. One record per track sits at lanes/<track-id>.html in the store, written
// under the same file lock and HTML ledger codec as the claim ledger.
package lane

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/htmlledger"
	"github.com/shakestzd/wipnote/core/models"
)

// DirName is the store subdirectory holding one lane record per track.
const DirName = "lanes"

// ErrNoLane reports that no lane record exists for the requested id.
var ErrNoLane = errors.New("lane: no lane record")

// OnCommit, when non-nil, runs after a lane record changes on disk, with the
// wipnote dir, the record's repo-relative path and a verb. cmd/wipnote sets it
// to the commit-queue producer, the same seam the claim ledger uses, because
// core/ may not import internal/.
var OnCommit func(wipnoteDir, relPath, action string)

const laneHeader = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>Lane</title></head><body>
<main>
<table data-lane-ledger="true">
<thead><tr><th>Item</th><th>Branch</th><th>Worktree</th><th>Base</th><th>Pull request</th><th>Stage</th></tr></thead>
<tbody>
`

const laneFooter = `</tbody>
</table>
</main>
</body></html>
`

var laneFormat = htmlledger.Format{
	Name:        "lane",
	Header:      laneHeader,
	Footer:      laneFooter,
	RowSelector: `table[data-lane-ledger] tbody tr`,
	TempPattern: ".lane-*.tmp",
}

// Store reads and writes lane records for one project.
type Store struct {
	wipnoteDir string
	dir        string
}

// NewStore returns a Store for the lanes folder under wipnoteDir. The folder
// is made on first write, so a reader leaves nothing behind.
func NewStore(wipnoteDir string) *Store {
	return &Store{wipnoteDir: wipnoteDir, dir: filepath.Join(wipnoteDir, DirName)}
}

// Path returns the record file for laneID.
func (s *Store) Path(laneID string) string {
	return filepath.Join(s.dir, slugify(laneID)+".html")
}

// Read returns the lane record for laneID, or ErrNoLane.
func (s *Store) Read(laneID string) (*models.Lane, error) {
	l, err := readFile(s.Path(laneID))
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("%w for %s", ErrNoLane, laneID)
	}
	return l, err
}

// Write replaces the lane record under its lock.
func (s *Store) Write(l *models.Lane) error {
	return s.Update(l.TrackID, func(cur *models.Lane) error {
		*cur = *l
		return nil
	})
}

// Update reads the lane for laneID (a fresh open lane when none exists),
// applies fn and writes the result, all under the record's lock. fn returning
// an error writes nothing.
func (s *Store) Update(laneID string, fn func(*models.Lane) error) error {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()

	cur, err := readFile(path)
	if os.IsNotExist(err) {
		cur, err = &models.Lane{TrackID: laneID, State: models.LaneOpen}, nil
	}
	if err != nil {
		return err
	}
	if err := fn(cur); err != nil {
		return err
	}
	return s.writeLocked(path, cur)
}

// writeLocked validates and writes cur to path. The caller holds the lock.
func (s *Store) writeLocked(path string, cur *models.Lane) error {
	if err := cur.Validate(); err != nil {
		return err
	}
	now := time.Now().UTC()
	if cur.CreatedAt.IsZero() {
		cur.CreatedAt = now
	}
	if cur.UpdatedAt.IsZero() {
		cur.UpdatedAt = now
	}
	if err := laneFormat.WriteAll(path, marshalLane(cur)); err != nil {
		return err
	}
	s.notify(path, "update")
	return nil
}

// RemoveEntry drops want's entry from the lane in one locked step, only
// while the entry is still the one want describes: same branch, base and
// start time. A newer start of the same item keeps its entry. When dropEmpty
// is set and no entry is left, it deletes the record in that same step, so it
// can never drop an entry another item added in between. It never deletes a
// record `lane open <track>` made on purpose. removed reports whether the
// entry was dropped.
//
// restorePending puts back the item's lane pending marker that the open
// cleared, so a failed restart leaves the item as it found it.
func (s *Store) RemoveEntry(laneID string, want models.LaneItem, dropEmpty, restorePending bool) (removed bool, err error) {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()

	cur, err := readFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !sameEntry(cur, want) {
		return false, nil
	}
	kept := cur.Items[:0]
	for _, it := range cur.Items {
		if it.ItemID != want.ItemID {
			kept = append(kept, it)
		}
	}
	cur.Items = kept
	if restorePending && !cur.IsPending(want.ItemID) {
		cur.Pending = append(cur.Pending, want.ItemID)
	}
	if len(kept) == 0 && dropEmpty && !cur.Explicit && len(cur.Pending) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return false, err
		}
		s.notify(path, "remove")
		return true, nil
	}
	cur.UpdatedAt = time.Now().UTC()
	return true, s.writeLocked(path, cur)
}

// HoldsEntry reports whether the lane still holds the entry want describes:
// same item, branch, base and start time. A missing record holds nothing.
func (s *Store) HoldsEntry(laneID string, want models.LaneItem) (bool, error) {
	cur, err := readFile(s.Path(laneID))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return sameEntry(cur, want), nil
}

func sameEntry(l *models.Lane, want models.LaneItem) bool {
	it := l.Item(want.ItemID)
	return it != nil && it.Branch == want.Branch && it.BaseSHA == want.BaseSHA && it.StartedAt.Equal(want.StartedAt)
}

// Ensure opens a lane record for laneID on purpose, as `lane open <track>`
// does, and marks it explicit so no failed start deletes it. created reports
// whether this call wrote a new record; it is decided under the record lock.
func (s *Store) Ensure(laneID string) (*models.Lane, bool, error) {
	created := false
	err := s.Update(laneID, func(l *models.Lane) error {
		created = l.CreatedAt.IsZero()
		l.Explicit = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	l, err := s.Read(laneID)
	return l, created, err
}

// MarkPending records that itemID's start skipped the lane because the repo
// had no commit to cut from, so its next start opens the lane.
func (s *Store) MarkPending(laneID, itemID string) error {
	return s.Update(laneID, func(l *models.Lane) error {
		if !l.IsPending(itemID) {
			l.Pending = append(l.Pending, itemID)
			l.UpdatedAt = time.Now().UTC()
		}
		return nil
	})
}

// HasPending reports whether itemID carries a lane pending marker in laneID.
// A missing record holds no marker.
func (s *Store) HasPending(laneID, itemID string) (bool, error) {
	l, err := s.Read(laneID)
	if errors.Is(err, ErrNoLane) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return l.IsPending(itemID), nil
}

// SetState moves an existing lane to state.
func (s *Store) SetState(laneID string, state models.LaneState) error {
	if _, err := s.Read(laneID); err != nil {
		return err
	}
	return s.Update(laneID, func(l *models.Lane) error {
		l.State = state
		l.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// Remove deletes the record for laneID under its lock. A missing record is
// not an error.
func (s *Store) Remove(laneID string) error {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	s.notify(path, "remove")
	return nil
}

// List returns every lane record, ordered by track id.
func (s *Store) List() ([]models.Lane, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, "*.html"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	lanes := make([]models.Lane, 0, len(files))
	for _, f := range files {
		l, err := readFile(f)
		if err != nil {
			return nil, err
		}
		lanes = append(lanes, *l)
	}
	return lanes, nil
}

// FindByItem returns the lane holding an entry for itemID, or ErrNoLane.
func (s *Store) FindByItem(itemID string) (*models.Lane, error) {
	lanes, err := s.List()
	if err != nil {
		return nil, err
	}
	for i := range lanes {
		if lanes[i].Item(itemID) != nil {
			return &lanes[i], nil
		}
	}
	return nil, fmt.Errorf("%w holds item %s", ErrNoLane, itemID)
}

// relPath is path relative to the repo that holds the store, for commit
// intents. It never returns an absolute host path.
func (s *Store) relPath(path string) string {
	if rel, err := filepath.Rel(filepath.Dir(s.wipnoteDir), path); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Join(filepath.Base(s.wipnoteDir), DirName, filepath.Base(path)))
}

func (s *Store) notify(path, action string) {
	if OnCommit != nil {
		OnCommit(s.wipnoteDir, s.relPath(path), action)
	}
}

// slugify folds anything outside [A-Za-z0-9-] to "-", so an id can never
// name a path outside the lanes folder.
func slugify(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	if strings.Trim(b.String(), "-") == "" {
		return "unknown"
	}
	return b.String()
}

// marshalLane renders the lane row, then one row per item.
func marshalLane(l *models.Lane) [][]byte {
	rows := [][]byte{marshalHead(l)}
	for _, it := range l.Items {
		rows = append(rows, marshalItem(it))
	}
	return rows
}

func marshalHead(l *models.Lane) []byte {
	var buf bytes.Buffer
	buf.WriteString("<tr")
	htmlledger.WriteAttr(&buf, "data-lane-id", l.TrackID)
	htmlledger.WriteAttr(&buf, "data-state", string(l.State))
	htmlledger.WriteAttr(&buf, "data-created", formatTime(l.CreatedAt))
	htmlledger.WriteAttr(&buf, "data-updated", formatTime(l.UpdatedAt))
	if l.Explicit {
		htmlledger.WriteAttr(&buf, "data-explicit", "true")
	}
	if len(l.Pending) > 0 {
		htmlledger.WriteAttr(&buf, "data-pending", strings.Join(l.Pending, " "))
	}
	buf.WriteString(">")
	htmlledger.WriteCell(&buf, "lane", l.TrackID)
	htmlledger.WriteCell(&buf, "state", string(l.State))
	buf.WriteString("</tr>\n")
	return buf.Bytes()
}

func marshalItem(it models.LaneItem) []byte {
	var buf bytes.Buffer
	pr := ""
	if it.PullRequest > 0 {
		pr = strconv.Itoa(it.PullRequest)
	}
	buf.WriteString("<tr")
	htmlledger.WriteAttr(&buf, "data-item-id", it.ItemID)
	htmlledger.WriteAttr(&buf, "data-kind", it.Kind)
	htmlledger.WriteAttr(&buf, "data-branch", it.Branch)
	htmlledger.WriteAttr(&buf, "data-worktree", it.Worktree)
	htmlledger.WriteAttr(&buf, "data-base-ref", it.BaseRef)
	htmlledger.WriteAttr(&buf, "data-base-sha", it.BaseSHA)
	htmlledger.WriteAttr(&buf, "data-pull-request", pr)
	htmlledger.WriteAttr(&buf, "data-land-stage", string(it.LandStage))
	htmlledger.WriteAttr(&buf, "data-author-runs", jsonAttr(it.AuthorRuns, len(it.AuthorRuns) > 0))
	htmlledger.WriteAttr(&buf, "data-review", jsonAttr(it.Review, it.Review != nil))
	htmlledger.WriteAttr(&buf, "data-started", formatTime(it.StartedAt))
	buf.WriteString(">")
	htmlledger.WriteCell(&buf, "item", it.ItemID)
	htmlledger.WriteCell(&buf, "branch", it.Branch)
	htmlledger.WriteCell(&buf, "worktree", it.Worktree)
	htmlledger.WriteCell(&buf, "base", it.BaseSHA)
	htmlledger.WriteCell(&buf, "pull-request", pr)
	htmlledger.WriteCell(&buf, "stage", string(it.LandStage))
	buf.WriteString("</tr>\n")
	return buf.Bytes()
}

func jsonAttr(v any, present bool) string {
	if !present {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func readFile(path string) (*models.Lane, error) {
	var l models.Lane
	var parseErr error
	err := laneFormat.ReadRows(path, func(row *goquery.Selection) {
		if id := htmlledger.Attr(row, "data-lane-id"); id != "" {
			l.TrackID = id
			l.State = models.LaneState(htmlledger.Attr(row, "data-state"))
			l.CreatedAt = parseTime(htmlledger.Attr(row, "data-created"))
			l.UpdatedAt = parseTime(htmlledger.Attr(row, "data-updated"))
			l.Explicit = htmlledger.Attr(row, "data-explicit") == "true"
			if raw := htmlledger.Attr(row, "data-pending"); raw != "" {
				l.Pending = strings.Fields(raw)
			}
			return
		}
		if htmlledger.Attr(row, "data-item-id") == "" {
			return
		}
		it, err := parseItem(row)
		if err != nil && parseErr == nil {
			parseErr = err
		}
		l.Items = append(l.Items, it)
	})
	if err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, fmt.Errorf("lane: parse %s: %w", filepath.Base(path), parseErr)
	}
	return &l, nil
}

func parseItem(row *goquery.Selection) (models.LaneItem, error) {
	it := models.LaneItem{
		ItemID:    htmlledger.Attr(row, "data-item-id"),
		Kind:      htmlledger.Attr(row, "data-kind"),
		Branch:    htmlledger.Attr(row, "data-branch"),
		Worktree:  htmlledger.Attr(row, "data-worktree"),
		BaseRef:   htmlledger.Attr(row, "data-base-ref"),
		BaseSHA:   htmlledger.Attr(row, "data-base-sha"),
		LandStage: models.LandStage(htmlledger.Attr(row, "data-land-stage")),
		StartedAt: parseTime(htmlledger.Attr(row, "data-started")),
	}
	if pr := htmlledger.Attr(row, "data-pull-request"); pr != "" {
		n, err := strconv.Atoi(pr)
		if err != nil {
			return it, fmt.Errorf("item %s pull request %q: %w", it.ItemID, pr, err)
		}
		it.PullRequest = n
	}
	if raw := htmlledger.Attr(row, "data-author-runs"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &it.AuthorRuns); err != nil {
			return it, fmt.Errorf("item %s author runs: %w", it.ItemID, err)
		}
	}
	if raw := htmlledger.Attr(row, "data-review"); raw != "" {
		it.Review = &models.LaneReview{}
		if err := json.Unmarshal([]byte(raw), it.Review); err != nil {
			return it, fmt.Errorf("item %s review: %w", it.ItemID, err)
		}
	}
	return it, nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
