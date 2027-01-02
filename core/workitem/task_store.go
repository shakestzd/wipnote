package workitem

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
)

// TaskStore selects a single item or the session family's unclaimed steps.
type TaskStore struct {
	family  *Collection
	root    string
	item    *Collection
	id      string
	refresh func() (string, error)
}

// RecheckFamily resolves the destination under the family lock before writing.
func (s TaskStore) RecheckFamily(refresh func() (string, error)) TaskStore {
	s.refresh = refresh
	return s
}

func (p *Project) Tasks(family, id string) TaskStore {
	s := TaskStore{family: newCollection(p.Base, "tasks", "tasks"), root: paths.FamilyTaskID(family)}
	return s.destination(id)
}

func (s TaskStore) destination(id string) TaskStore {
	s.id, s.item = id, nil
	if kind, dir, ok := lookupIDPrefix(id); ok && filepath.Base(id) == id {
		s.item = newCollection(s.family.base, dir, kind)
	}
	return s
}

func newTaskID() string { return "t" + rand.Text()[:16] }

// Keep the first occurrence as the dependency target. Derive stable IDs
// for legacy, empty and repeated step IDs.
func taskIDs(n *models.Node) {
	normalizeTaskIDs(n, map[string]bool{})
}

func normalizeTaskIDs(n *models.Node, used map[string]bool) {
	ids := map[string]string{}
	for i := range n.Steps {
		step := &n.Steps[i]
		key := step.StepID
		id := key
		if len(key) != 17 || !strings.HasPrefix(key, "t") || used[id] {
			seed := key
			if seed == "" {
				seed = fmt.Sprintf("#%d", i)
			}
			for {
				hash := sha256.Sum256([]byte(n.ID + "\x00" + seed))
				id = fmt.Sprintf("t%x", hash[:8])
				if !used[id] {
					break
				}
				seed += "#"
			}
		}
		step.StepID = id
		used[id] = true
		if _, ok := ids[key]; !ok && key != "" {
			ids[key] = id
		}
	}
	for i := range n.Steps {
		for j, key := range n.Steps[i].DependsOn {
			if id, ok := ids[key]; ok {
				n.Steps[i].DependsOn[j] = id
			}
		}
	}
}

func (s TaskStore) read() (*models.Node, error) {
	if s.id == "" {
		return s.family.Get(s.root)
	}
	if s.item == nil {
		return nil, fmt.Errorf("invalid task item %q", s.id)
	}
	return s.item.Get(s.id)
}

func (s TaskStore) List() ([]Task, error) {
	if err := s.recoverFamily(); err != nil {
		return nil, err
	}
	n, err := s.read()
	if s.id == "" && errors.Is(err, os.ErrNotExist) {
		return []Task{}, nil
	}
	if err != nil {
		return nil, err
	}
	taskIDs(n)
	return tasksFromSteps(n.Steps), nil
}

func (s TaskStore) change(fn func(*models.Node) error) error {
	edit := func(n *models.Node) error {
		taskIDs(n)
		n.UpdatedAt = time.Now().UTC()
		return fn(n)
	}
	if s.id == "" {
		return s.changeFamily(edit)
	}
	if err := s.recoverFamily(); err != nil {
		return err
	}
	return s.editItem(edit)
}

func (s TaskStore) editItem(edit func(*models.Node) error) error {
	if s.item == nil {
		return fmt.Errorf("invalid task item %q", s.id)
	}
	_, err := s.item.mutateNode(s.id, edit)
	return err
}

func (s TaskStore) changeFamily(edit func(*models.Node) error) error {
	if err := os.MkdirAll(s.family.Dir(), 0755); err != nil {
		return fmt.Errorf("create family task directory: %w", err)
	}
	unlock, err := LockFeatureForWrite(s.family.nodePath(s.root))
	if err != nil {
		return err
	}
	defer unlock()
	if edit != nil && s.refresh != nil {
		id, err := s.refresh()
		if err != nil {
			return err
		}
		s = s.destination(id)
	}
	n, err := s.family.Get(s.root)
	if errors.Is(err, os.ErrNotExist) {
		n = &models.Node{ID: s.root, Type: "tasks", Title: "Session tasks", CreatedAt: time.Now().UTC()}
	} else if err != nil {
		return err
	}
	if err := s.finishMove(n); err != nil {
		return err
	}
	if edit == nil {
		return nil
	}
	if s.id != "" {
		return s.editItem(edit)
	}
	if err := edit(n); err != nil {
		return err
	}
	_, err = s.family.writeNodeUnlocked(n)
	return err
}

func (s TaskStore) MoveUnfinished() error {
	if s.id == "" {
		return fmt.Errorf("cannot move tasks without an item")
	}
	return s.recoverFamily()
}

// HasUnfinishedFamilyTasks is a read-only check, also safe under changeFamily's lock.
func (s TaskStore) HasUnfinishedFamilyTasks() (bool, error) {
	n, err := s.family.Get(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, step := range n.Steps {
		if !step.Completed {
			return true, nil
		}
	}
	return false, nil
}

// A first writer holds the lock before it creates the family file.
func (s TaskStore) HasFamilyTasks() (bool, error) {
	path := s.family.nodePath(s.root)
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		_, err = os.Stat(itemLockPath(path))
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s TaskStore) recoverFamily() error {
	if present, err := s.HasFamilyTasks(); err != nil || !present {
		return err
	}
	return s.changeFamily(nil)
}

func taskProperty(n *models.Node, key, value string) {
	if n.Properties == nil {
		n.Properties = map[string]any{}
	}
	n.Properties[key] = value
}

// Hold the family lock from the intent write through the destination receipt
// and cleanup. A retry must use the original item even after a switch.
func (s TaskStore) finishMove(f *models.Node) error {
	id, _ := f.Properties["task-destination"].(string)
	token, _ := f.Properties["task-transfer"].(string)
	if id == "" && s.id == "" {
		return nil
	}
	var open, done []models.Step
	for _, step := range f.Steps {
		if step.Completed {
			done = append(done, step)
		} else {
			open = append(open, step)
		}
	}
	if len(open) == 0 {
		return nil
	}
	if id == "" {
		id, token = s.id, newTaskID()
		taskProperty(f, "task-destination", id)
		taskProperty(f, "task-transfer", token)
		if _, err := s.family.writeNodeUnlocked(f); err != nil {
			return err
		}
	}
	if err := s.destination(id).receiveTasks(open, token); err != nil {
		return fmt.Errorf("move tasks to %s: %w", id, err)
	}
	f.Steps = done
	delete(f.Properties, "task-destination")
	delete(f.Properties, "task-transfer")
	if len(done) == 0 {
		return os.Remove(s.family.nodePath(s.root))
	}
	_, err := s.family.writeNodeUnlocked(f)
	return err
}

func (s TaskStore) receiveTasks(open []models.Step, token string) error {
	return s.editItem(func(item *models.Node) error {
		// Other families may move to this item before this family recovers.
		key := "task-receipt-" + s.root
		if item.Properties[key] == token {
			return nil
		}
		taskIDs(item)
		used := make(map[string]bool, len(item.Steps))
		for _, s := range item.Steps {
			used[s.StepID] = true
		}
		normalizeTaskIDs(&models.Node{ID: item.ID, Steps: open}, used)
		item.Steps = append(item.Steps, open...)
		taskProperty(item, key, token)
		item.UpdatedAt = time.Now().UTC()
		return nil
	})
}
