package session

import (
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func systemLoad() (float64, swapReading, error) {
	return darwinLoad(unix.SysctlRaw)
}

func darwinLoad(read func(string, ...int) ([]byte, error)) (float64, swapReading, error) {
	// Darwin sys/sysctl.h: three fixpt_t values, padding and a long scale.
	order := binary.NativeEndian
	var avg float64
	load, err := read("vm.loadavg")
	if err != nil {
		err = fmt.Errorf("vm.loadavg: %w", err)
	} else if len(load) < 24 || order.Uint64(load[16:]) == 0 {
		err = errors.New("invalid vm.loadavg data")
	} else {
		avg = float64(order.Uint32(load)) / float64(order.Uint64(load[16:]))
	}
	free, swapErr := darwinFreeSwap(read)
	return avg, free, errors.Join(err, swapErr)
}

func darwinFreeSwap(read func(string, ...int) ([]byte, error)) (swapReading, error) {
	pressure, err := read("kern.memorystatus_vm_pressure_level")
	if err != nil {
		return swapReading{free: -1}, fmt.Errorf("kern.memorystatus_vm_pressure_level: %w", err)
	}
	if len(pressure) < 4 {
		return swapReading{free: -1}, errors.New("invalid memory pressure data")
	}
	swap, err := read("vm.swapusage")
	if err != nil {
		return swapReading{free: -1}, fmt.Errorf("vm.swapusage: %w", err)
	}
	// xsw_usage starts with total and available bytes.
	if len(swap) < 16 {
		return swapReading{free: -1}, errors.New("invalid vm.swapusage data")
	}
	order := binary.NativeEndian
	return darwinSwapMiB(order.Uint32(pressure), order.Uint64(swap), order.Uint64(swap[8:])), nil
}

func darwinSwapMiB(pressure uint32, total, free uint64) swapReading {
	// XNU exports dispatch flags. Swap files can grow at normal pressure.
	const warning, critical = 2, 4
	reading := swapMiB(total, free)
	if pressure != warning && pressure != critical {
		reading.free = -1
	}
	return reading
}
