// Package procid names a process by its pid and start time, and finds the
// harness process (Claude, Codex, agy) that a hook runs under.
package procid

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

// proc is what the system says about one process.
type proc struct {
	parent int
	name   string // the executable's base name, cut by the system
	start  string // when it started, so a reused pid is another process
}

// maxDepth bounds the walk to the harness. A hook is one to three levels
// below it: Claude runs it directly, Codex and agy through a shell.
const maxDepth = 16

// launchers sit between a harness and its hook and are never the harness.
var launchers = []string{"sh", "bash", "zsh", "dash", "ash", "ksh", "mksh", "fish", "csh", "tcsh", "nu",
	"elvish", "xonsh", "pwsh", "busybox", "env", "timeout", "wipnote"}

// Harness identifies the harness process this hook runs under: its nearest
// ancestor that is not a shell or another launcher. ok is false when the
// system does not tell.
func Harness() (id string, ok bool) {
	pid := os.Getppid()
	for range maxDepth {
		p, found := lookup(pid)
		if pid <= 1 || !found {
			return "", false
		}
		if !slices.Contains(launchers, strings.TrimPrefix(p.name, "-")) {
			return format(pid, p), true
		}
		pid = p.parent
	}
	return "", false
}

// Self identifies the calling process. ok is false when the system does not
// tell.
func Self() (id string, ok bool) { return Of(os.Getpid()) }

// Of identifies the process with this pid. ok is false when it does not run or
// the system does not tell.
func Of(pid int) (id string, ok bool) {
	p, found := lookup(pid)
	if !found {
		return "", false
	}
	return format(pid, p), true
}

// Alive reports whether the process that id names still runs. One that exited
// and was not reaped yet does not.
func Alive(id string) bool {
	head, _, _ := strings.Cut(id, "@")
	pid, err := strconv.Atoi(head)
	if err != nil || pid <= 1 {
		return false
	}
	p, ok := lookup(pid)
	return ok && format(pid, p) == id
}

func format(pid int, p proc) string { return strconv.Itoa(pid) + "@" + p.start }
