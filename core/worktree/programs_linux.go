package worktree

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// programUsing names a program that runs from, has open or works in a path that
// holds mark, or returns "". It skips a process that ends meanwhile.
//
// Limit: it also skips a process whose /proc links it may not read, such as one
// of another user, and says nothing about it. A worktree that only such a
// process uses can therefore be removed. Treating every unreadable process as a
// user of the folder would block each removal on a shared machine.
func programUsing(mark string) (string, error) {
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return "", err
	}
	// Without its own entry /proc is not the one of this system.
	if _, err := os.Readlink("/proc/self/cwd"); err != nil {
		return "", err
	}
	for _, p := range procs {
		if _, err := strconv.Atoi(p.Name()); err != nil {
			continue
		}
		dir := filepath.Join("/proc", p.Name())
		links := []string{filepath.Join(dir, "cwd"), filepath.Join(dir, "root"), filepath.Join(dir, "exe")}
		fds, _ := os.ReadDir(filepath.Join(dir, "fd"))
		for _, fd := range fds {
			links = append(links, filepath.Join(dir, "fd", fd.Name()))
		}
		for _, link := range links {
			if target, err := os.Readlink(link); err == nil && strings.Contains(target, mark) {
				name, _ := os.ReadFile(filepath.Join(dir, "comm"))
				return describeProgram(strings.TrimSpace(string(name)), p.Name()), nil
			}
		}
	}
	return "", nil
}
