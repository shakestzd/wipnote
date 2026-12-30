//go:build linux || darwin

package config

import (
	"io/fs"
	"os"
	"syscall"
)

// exchangeFiles swaps two names in dir in one step. A filesystem that cannot
// do so (NFS, for example) returns an error, and the write is refused.
func exchangeFiles(dir *os.Root, a, b string) error {
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	return swapNames(int(f.Fd()), a, b)
}

func hardLinked(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink > 1
}
