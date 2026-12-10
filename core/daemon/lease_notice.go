package daemon

import (
	"fmt"
	"strconv"
	"strings"
)

// OlderOwnerNotice returns one line for the launcher to print about an older
// wipnote writer for this project, or "" (bug-5ca53f70, bug-a033f695). res is
// what the launcher's ensure did.
//
// A replaced daemon gets one line that says so. A legacy owner of writer.pid
// is never stopped: it predates the heartbeat lease and cannot verify that it
// still owns it. A heartbeat owner of an older version does verify its lease
// (Lease.Verify in exitReason). The launcher replaces it when no session holds
// it, so a notice here names the sessions that kept it running.
func OlderOwnerNotice(projectRoot, selfVersion string, res EnsureResult) string {
	if old := res.Replaced; old != nil {
		return fmt.Sprintf("wipnote: replaced this project's older writer daemon (%s, pid %d) with this version.",
			old.Version, old.PID)
	}
	state := InspectLease(projectRoot)
	switch {
	case state.Status == LeaseLegacyHeld:
		return fmt.Sprintf("wipnote: an older wipnote writer (pid %d) holds this project's legacy lease; "+
			"it is left running. Stop it to let this version start its own.", state.LegacyPID)
	case state.Record != nil && versionOlder(state.Record.Version, selfVersion):
		return fmt.Sprintf("wipnote: this project's writer daemon runs an older wipnote (%s, pid %d); %s",
			state.Record.Version, state.Record.PID, heldByPhrase(res.OlderHeldBy))
	}
	return ""
}

// heldByPhrase says why an older daemon was left running.
func heldByPhrase(n int) string {
	switch {
	case n == 1:
		return "1 session uses it, so it is left running."
	case n > 1:
		return fmt.Sprintf("%d sessions use it, so it is left running.", n)
	}
	return "it is left running."
}

// versionOlder reports whether release version a is older than b. A version
// that is not dotted numbers ("dev", "") compares as neither older nor newer.
func versionOlder(a, b string) bool {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	if !okA || !okB {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] < vb[i]
		}
	}
	return false
}

// parseVersion reads "v1.2.3", "1.2" or "1.2.3-rc1" as three numbers.
func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if v == "" || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
