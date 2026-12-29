package procid

import (
	"strconv"
	"strings"
)

// parseStat reads a Linux /proc/<pid>/stat line. The name is in parentheses
// and may hold spaces and parentheses itself, so the fields after it are
// counted from the last closing one. A process that exited but was not reaped
// yet (state Z or X) is gone.
func parseStat(line string) (proc, bool) {
	open, end := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')')
	if open < 0 || end < open {
		return proc{}, false
	}
	const state, ppid, starttime = 0, 1, 19 // stat fields 3, 4 and 22, counted from field 3
	f := strings.Fields(line[end+1:])
	if len(f) <= starttime || strings.Contains("ZXx", f[state]) {
		return proc{}, false
	}
	parent, err := strconv.Atoi(f[ppid])
	if err != nil {
		return proc{}, false
	}
	return proc{parent: parent, name: line[open+1 : end], start: f[starttime]}, true
}
