package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/filelock"
)

// FreshEstimate is what a notice says a fresh session costs: the measured
// median first call, or the configured value while too few were measured.
type FreshEstimate struct {
	Units    float64
	Sessions int // how many sessions the median covers; 0 for the configured value
}

func (e FreshEstimate) String() string {
	from := "configured estimate"
	if e.Sessions > 0 {
		from = fmt.Sprintf("measured median of %d fresh sessions", e.Sessions)
	}
	return "~" + HumanTokens(e.Units) + " units (" + from + ")"
}

// Source is the one word for where the value comes from.
func (e FreshEstimate) Source() string {
	if e.Sessions > 0 {
		return "measured"
	}
	return "configured"
}

// EstimateFresh applies the report's first-call figure to the last WindowDays
// days. Every caller shares one saved value per store, so most calls read one
// small file. What could not be read or saved is returned next to the estimate;
// without a measured value that is the configured one.
func EstimateFresh(storeDir, root string, cfg Config, oneHour bool, now time.Time) (FreshEstimate, []Unreadable) {
	configured := FreshEstimate{Units: RewriteUnits(int64(cfg.FreshSessionTokens), oneHour)}
	if storeDir == "" {
		return configured, nil
	}
	cost, bad := recentFirstCall(storeDir, root, now)
	if !cost.Enough {
		return configured, bad
	}
	return FreshEstimate{Units: cost.Median, Sessions: cost.Sessions}, bad
}

// estimateMaxAge is how long a measured first-call cost is used again. The
// median covers WindowDays days, so the sessions of one hour hardly move it,
// while the band asks twice a minute and a measurement opens one transcript per
// fresh session.
const estimateMaxAge = time.Hour

// savedCost is the measurement as the store keeps it. The configured value
// depends on the caller, so it is not saved.
type savedCost struct {
	Measured    time.Time `json:"measured"`
	Transcripts string    `json:"transcripts"` // the folder it was measured in
	FirstCallCost
}

// estimatePath is the store's saved measurement. The suffix keeps it under the
// managed .gitignore's rule for runtime files.
func estimatePath(storeDir string) string {
	return filepath.Join(storeDir, "usage", "fresh-estimate.jsonl")
}

// recentFirstCall returns the saved measurement while it is fresh, and measures
// and saves it otherwise. A file that fails only costs the measurement.
func recentFirstCall(storeDir, root string, now time.Time) (FirstCallCost, []Unreadable) {
	path := estimatePath(storeDir)
	var bad []Unreadable
	saved, err := loadCost(path)
	if err != nil {
		bad = append(bad, Unreadable{Path: path, Error: err.Error()})
	} else if age := now.Sub(saved.Measured); saved.Transcripts == root && age >= 0 && age < estimateMaxAge {
		return saved.FirstCallCost, nil
	}
	cost, listed, more := measureFirstCall(storeDir, root, now)
	bad = append(bad, more...)
	if !listed {
		return cost, bad // the folder can be back at the next call
	}
	if err := saveCost(path, savedCost{now.UTC(), root, cost}); err != nil {
		bad = append(bad, Unreadable{Path: path, Error: err.Error()})
	}
	return cost, bad
}

// loadCost reads a saved measurement; the zero value when there is none.
func loadCost(path string) (savedCost, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return savedCost{}, nil
	}
	var c savedCost
	if err == nil {
		err = json.Unmarshal(data, &c)
	}
	if err == nil && (c.Sessions < 0 || c.Median < 0 || c.Sessions > 0 && c.Median == 0) {
		err = errors.New("no possible first-call cost")
	}
	c.Enough = c.Sessions >= MinSample
	return c, err
}

// saveCost replaces the saved measurement in one step, and removes what a killed
// writer left more than estimateMaxAge before c was measured. A container worker
// writes only files it alone owns. A store without a usage folder has no fresh
// sessions, so there is nothing worth saving and no folder is made for it.
func saveCost(path string, c savedCost) error {
	if containerwrite.Active() {
		return nil
	}
	if _, err := os.Stat(filepath.Dir(path)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return errors.Join(
		filelock.RemoveStaleTemps(path, c.Measured.Add(-estimateMaxAge)),
		filelock.WriteFileAtomic(path, append(data, '\n'), 0o644))
}

// measureFirstCall reads the start of each fresh session's transcript under
// root. listed is false when root itself could not be read.
func measureFirstCall(storeDir, root string, now time.Time) (cost FirstCallCost, listed bool, bad []Unreadable) {
	log := ReadFreshLog(storeDir)
	bad = log.Unreadable
	fresh := log.freshSessions(now.Add(-Window), now)
	if len(fresh) < MinSample {
		return cost, true, bad
	}
	folders, err := os.ReadDir(root)
	if err != nil {
		return cost, false, append(bad, Unreadable{Path: root, Error: err.Error()})
	}
	var firsts []Call
	for id := range fresh {
		c, ok, err := firstCall(root, folders, id)
		if err != nil {
			bad = append(bad, *err)
		}
		if ok {
			firsts = append(firsts, c)
		}
	}
	return firstCallCost(firsts), true, bad
}

// firstCallReach is how far into a transcript the first call is looked for.
const firstCallReach = 8 << 20

// firstCall finds session's transcript in the project folders of root and
// returns the first call of its own.
func firstCall(root string, folders []os.DirEntry, session string) (Call, bool, *Unreadable) {
	for _, d := range folders {
		path := filepath.Join(root, d.Name(), session+".jsonl")
		f, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) || d.Type().IsRegular() {
			continue
		}
		if err != nil {
			return Call{}, false, &Unreadable{Path: path, Error: err.Error()}
		}
		defer f.Close()
		br := bufio.NewReaderSize(io.LimitReader(f, firstCallReach), 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			if c, ok := ParseCall(line); ok && isOwnCall(c, false) {
				return c, true, nil
			}
			if errors.Is(err, io.EOF) {
				return Call{}, false, nil
			}
			if err != nil {
				return Call{}, false, &Unreadable{Path: path, Error: err.Error()}
			}
		}
	}
	return Call{}, false, nil
}
