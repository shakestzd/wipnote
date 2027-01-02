package daemon

import (
	"context"
	"time"
)

// Keeping a launcher attached (bug-a033f695).
//
// A daemon holds its attachments in memory. When a daemon is replaced, every
// launcher attached to it loses its hold, though its session keeps reaching
// the new daemon on the same socket path. A launcher that attached to the
// older daemon just after the replacing launcher's last ping is such a case.
// Without a hold, the new daemon may idle out under that session once the
// replacing launcher exits, and the session's hooks pause on a dead socket.
//
// So a launcher re-attaches on an interval for as long as its session runs.
// Attach is idempotent, so a daemon that already holds the launcher only
// sees one more request. KeepAttached never starts a daemon.

// KeepAttachedInterval is how often a launcher re-attaches. It is far inside
// DefaultIdleTimeout, so a lost hold is restored long before the new daemon
// could judge itself idle.
const KeepAttachedInterval = 30 * time.Second

// KeepAttached attaches pid to whatever daemon serves projectRoot every
// interval until ctx ends. Errors are ignored: no daemon, or one that is
// between a stop and a start, is tried again on the next tick.
func KeepAttached(ctx context.Context, projectRoot string, pid int, interval time.Duration) {
	client := NewReadClient(projectRoot)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			attachCtx, cancel := context.WithTimeout(ctx, interval)
			_, _ = client.Attach(attachCtx, pid)
			cancel()
		}
	}
}
