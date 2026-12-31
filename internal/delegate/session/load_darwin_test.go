package session

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func TestDarwinSwapPressure(t *testing.T) {
	for _, tc := range []struct {
		pressure    uint32
		total, free uint64
		want        int
	}{
		{1, 1024 << 20, 12 << 20, -1},
		{2, 1024 << 20, 12 << 20, 12},
		{4, 1024 << 20, 0, 0},
		{4, 0, 0, -1},
	} {
		if got := darwinSwapMiB(tc.pressure, tc.total, tc.free).free; got != tc.want {
			t.Errorf("pressure %d, free %d: got %d MiB, want %d", tc.pressure, tc.free, got, tc.want)
		}
	}
}

func TestDarwinIndependentReadings(t *testing.T) {
	load := make([]byte, 24)
	binary.NativeEndian.PutUint32(load, 18)
	binary.NativeEndian.PutUint64(load[16:], 2)
	swap := make([]byte, 16)
	binary.NativeEndian.PutUint64(swap, 128<<20)
	binary.NativeEndian.PutUint64(swap[8:], 12<<20)
	for _, tc := range []struct {
		bad  string
		avg  float64
		free int
	}{
		{"vm.loadavg", 0, 12}, {"vm.swapusage", 9, -1}, {"kern.memorystatus_vm_pressure_level", 9, -1},
	} {
		avg, swapRead, err := darwinLoad(func(name string, args ...int) ([]byte, error) {
			if name == tc.bad {
				return nil, errors.New("unavailable")
			}
			switch name {
			case "vm.loadavg":
				return load, nil
			case "vm.swapusage":
				return swap, nil
			default:
				return binary.NativeEndian.AppendUint32(nil, 2), nil
			}
		})
		if err == nil || !strings.Contains(err.Error(), tc.bad) || avg != tc.avg || swapRead.free != tc.free || (tc.bad == "vm.loadavg" && swapRead.total != 128) {
			t.Errorf("%s: avg=%g swap=%+v err=%v", tc.bad, avg, swapRead, err)
		}
	}
}
