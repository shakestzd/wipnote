package usage

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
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

// EstimateFresh applies the report's first-call figure to the last WindowDays
// days. It reads only the start of each fresh session's transcript under root,
// so a hook can call it.
func EstimateFresh(storeDir, root string, cfg Config, oneHour bool, now time.Time) (FreshEstimate, []Unreadable) {
	configured := FreshEstimate{Units: RewriteUnits(int64(cfg.FreshSessionTokens), oneHour)}
	if storeDir == "" {
		return configured, nil
	}
	log := ReadFreshLog(storeDir)
	bad := log.Unreadable
	fresh := log.freshSessions(now.Add(-Window), now)
	if len(fresh) < MinSample {
		return configured, bad
	}
	folders, _ := os.ReadDir(root) // no folder: no transcript, so the configured value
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
	cost := firstCallCost(firsts)
	if !cost.Enough {
		return configured, bad
	}
	return FreshEstimate{Units: cost.Median, Sessions: cost.Sessions}, bad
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
