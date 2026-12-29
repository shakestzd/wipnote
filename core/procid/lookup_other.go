//go:build !darwin && !linux

package procid

func lookup(int) (proc, bool) { return proc{}, false }
