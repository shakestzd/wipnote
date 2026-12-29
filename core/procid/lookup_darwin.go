package procid

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// zombie is SZOMB of <sys/proc.h>: the process exited and waits to be reaped.
const zombie = 5

func lookup(pid int) (proc, bool) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid || k.Proc.P_stat == zombie {
		return proc{}, false
	}
	at := k.Proc.P_starttime
	return proc{parent: int(k.Eproc.Ppid), name: unix.ByteSliceToString(k.Proc.P_comm[:]),
		start: fmt.Sprintf("%d.%06d", at.Sec, at.Usec)}, true
}
