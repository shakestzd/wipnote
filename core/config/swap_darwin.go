package config

import "golang.org/x/sys/unix"

func swapNames(fd int, a, b string) error {
	return unix.RenameatxNp(fd, a, fd, b, unix.RENAME_SWAP)
}
