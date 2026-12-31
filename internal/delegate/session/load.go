package session

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/internal/cli"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

type LoadLimits struct {
	MaxLoadPerCore      float64
	MinFreeSwapMiB      int
	MaxLocalWorkers     int
	SwapFloorConfigured bool
}

type MachineLoad struct {
	PerCore      float64
	FreeSwapMiB  int // -1 without swap or at normal macOS memory pressure
	Workers      int
	TotalSwapMiB int
}

func (m MachineLoad) Refusal(place string, l LoadLimits) string {
	floor := l.MinFreeSwapMiB
	if !l.SwapFloorConfigured && m.TotalSwapMiB > 0 {
		floor = min(floor, m.TotalSwapMiB/2)
	}
	switch {
	case place == "cloud":
		return ""
	case m.PerCore > l.MaxLoadPerCore:
		return fmt.Sprintf("load %g per core exceeds %g", m.PerCore, l.MaxLoadPerCore)
	case m.FreeSwapMiB >= 0 && m.FreeSwapMiB < floor:
		return fmt.Sprintf("%d MiB free swap below %d MiB", m.FreeSwapMiB, floor)
	case m.Workers >= l.MaxLocalWorkers:
		return fmt.Sprintf("%d local workers at limit %d", m.Workers, l.MaxLocalWorkers)
	}
	return ""
}

func ReadMachineLoad() (MachineLoad, error) {
	return withLocalWorkers(systemLoad())
}

func withLocalWorkers(avg float64, swap swapReading, readingsErr error) (MachineLoad, error) {
	m := MachineLoad{PerCore: avg / float64(runtime.NumCPU()), FreeSwapMiB: swap.free, TotalSwapMiB: swap.total}
	ps, err := exec.Command("ps", "-axww", "-o", "pid=,command=").Output()
	if err != nil {
		return m, errors.Join(readingsErr, fmt.Errorf("list local workers: %w", err))
	}
	m.Workers = localWorkers(string(ps), os.Getpid())
	return m, readingsErr
}

// Count the launcher, not its descendants or a one-shot's extra pane.
func localWorkers(lines string, self int) int {
	n := 0
	for line := range strings.SplitSeq(lines, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] == strconv.Itoa(self) || filepath.Base(f[1]) != "wipnote" {
			continue
		}
		args := f[2:]
		i := cli.CommandIndex(args)
		if i < 0 || i+1 >= len(args) {
			continue
		}
		args = args[i:]
		if ValidHarness(args[0]) && args[1] == "--in-place" {
			if args[0] != HarnessClaude || !oneShotLauncher(args[2:]) {
				n++
			}
			continue
		}
		if args[0] != "delegate" {
			continue
		}
		sub := args[1:]
		j := cli.CommandIndex(sub)
		// A spawned worker runs its own launcher, which the --in-place case counts.
		if j < 0 || sub[j] != "run" {
			continue
		}
		if j+1 == len(sub) || sub[j+1] != "--cloud" {
			n++
		}
	}
	return n
}

// Herdr's Claude one-shot gets a settings file in its run folder.
// The supervising delegate run already accounts for that worker.
func oneShotLauncher(args []string) bool {
	for i, arg := range args {
		if arg != "--settings" {
			continue
		}
		// ps splits paths at spaces. Only the final two components identify a run.
		for _, path := range args[i+1:] {
			if strings.HasPrefix(path, "--") {
				break
			}
			if filepath.Base(path) == runstore.FileClaudeSettings && runstore.ValidRunID(filepath.Base(filepath.Dir(path))) {
				return true
			}
		}
	}
	return false
}

type swapReading struct{ total, free int }

func swapMiB(total, free uint64) swapReading {
	if total == 0 {
		return swapReading{free: -1}
	}
	return swapReading{total: int(total >> 20), free: int(free >> 20)}
}
