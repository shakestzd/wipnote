package claimledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// Active contains the identities and start times needed to reconstruct missing
// audit rows. Closed is the previous write's bounded repair journal.
type holder struct {
	Item, Root, SwitchID, Reason string
	Version                      uint64
	Sharers                      map[string]string
	Active, Closed               []Episode
}

func holderPath(dir, item string) string { return filepath.Join(dir, "holder-"+slugify(item)+".json") }

func readHolder(path string) (holder, error) {
	var h holder
	data, err := os.ReadFile(path)
	if err != nil {
		return h, err
	}
	if err = json.Unmarshal(data, &h); err != nil || h.Version == 0 || h.Item == "" || holderPath(filepath.Dir(path), h.Item) != path {
		return holder{}, fmt.Errorf("invalid claim holder %s", path)
	}
	return h, nil
}

func (s *Store) loadHolder(item string) (holder, error) {
	h, err := readHolder(holderPath(s.shardDir(), item))
	if errors.Is(err, os.ErrNotExist) {
		return holder{Item: item, Sharers: map[string]string{}}, nil
	}
	if err == nil && h.Item != item {
		return holder{}, fmt.Errorf("holder key conflict for %s", item)
	}
	return h, err
}

func (s *Store) publish(h *holder) error {
	prior, err := s.loadHolder(h.Item)
	if err != nil {
		return err
	}
	if prior.Version != h.Version {
		return fmt.Errorf("claim holder changed for %s", h.Item)
	}
	h.Version++
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	path := holderPath(s.shardDir(), h.Item)
	if err = filelock.WriteFileAtomic(path, data, 0600); err != nil {
		return err
	}
	s.notify(path, "claim")
	return nil
}

func (h *holder) add(e Episode, reason string) {
	if h.Root == "" {
		h.Root = e.RootSessionID
	}
	if h.Root != e.RootSessionID && h.Sharers[e.RootSessionID] == "" {
		h.Sharers[e.RootSessionID] = reason
	}
	h.Active = append(h.Active, e)
	h.SwitchID = e.SwitchID
}

func (h *holder) finish(i int, outcome Outcome, at time.Time, id string) Episode {
	e := h.Active[i]
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if at.Before(e.StartedAt) {
		at = e.StartedAt
	}
	e.EndedAt, e.Outcome = at, outcome
	if id != "" {
		e.SwitchID = id
		h.SwitchID = id
	}
	h.Closed = append(h.Closed, e)
	h.Active = slices.Delete(h.Active, i, i+1)
	for _, a := range h.Active {
		if a.RootSessionID == e.RootSessionID {
			return e
		}
	}
	delete(h.Sharers, e.RootSessionID)
	if h.Root == e.RootSessionID {
		h.Root = ""
		if len(h.Active) > 0 {
			h.Root = h.Active[0].RootSessionID
			delete(h.Sharers, h.Root)
		}
	}
	return e
}

func holdersIn(dir string) ([]holder, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []holder
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "holder-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		h, err := readHolder(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

func (s *Store) holders() ([]holder, error) {
	if err := s.migrate(false); err != nil {
		return nil, err
	}
	local, err := holdersIn(s.shardDir())
	if err != nil || s.shardDir() == s.dir {
		return local, err
	}
	shared, err := holdersIn(s.dir)
	return append(local, shared...), err
}

// migrate serializes discovery before any new writer takes its item lock.
// An interrupted migration repeats only the items that lack a holder.
func (s *Store) migrate(writing bool) error {
	dir := s.shardDir()
	marker := filepath.Join(dir, ".holders-ready")
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	if !writing {
		files, err := shardsIn(dir)
		if err != nil || len(files) == 0 {
			return err
		}
	}
	release, err := filelock.GuardStrict(marker)
	if err != nil {
		return err
	}
	defer release()
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	files, err := shardsIn(dir)
	if err != nil {
		return err
	}
	rows, err := readFiles(files)
	if err != nil {
		return err
	}
	byItem := map[string][]Episode{}
	for _, e := range rows {
		if e.IsOpen() {
			byItem[e.WorkItemID] = append(byItem[e.WorkItemID], e)
		}
	}
	for item, claims := range byItem {
		err := s.migrateItem(item, claims)
		if err != nil {
			return err
		}
	}
	return filelock.WriteFileAtomic(marker, []byte("1\n"), 0600)
}

func (s *Store) migrateItem(item string, claims []Episode) error {
	return s.lockItems([]string{item}, func() error {
		h, err := s.loadHolder(item)
		if err != nil || h.Version != 0 {
			return err
		}
		for _, e := range claims {
			if e.RootSessionID == "" {
				e.RootSessionID = e.SessionID
			}
			h.add(e, "forced")
		}
		return s.publish(&h)
	})
}
