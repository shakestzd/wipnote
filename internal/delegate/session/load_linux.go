package session

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func systemLoad() (float64, swapReading, error) {
	var s unix.Sysinfo_t
	if err := unix.Sysinfo(&s); err != nil {
		return 0, swapReading{free: -1}, fmt.Errorf("sysinfo (load and swap): %w", err)
	}
	// Linux reports load in fixed point with SI_LOAD_SHIFT = 16.
	unit := uint64(s.Unit)
	return float64(s.Loads[0]) / 65536, swapMiB(uint64(s.Totalswap)*unit, uint64(s.Freeswap)*unit), nil
}
