package daemon

import (
	"context"
	"os"
)

// Replacing an older daemon (bug-a033f695).
//
// An attached launcher keeps a daemon from idling out. So when each new
// session attached to whatever daemon answered, an older daemon never exited
// and an upgrade never reached it. Now a launcher that finds an older
// heartbeat-format daemon with no attached launcher stops it and starts its
// own version. A daemon that other sessions hold is left alone: their hooks
// would pause if it went away.

// OlderWriterStopper stops the writer process pid for projectRoot. It must
// verify that pid is this project's wipnote writer before any signal, and
// return only once the process has exited. A non-nil error means the daemon
// may still run.
type OlderWriterStopper func(ctx context.Context, projectRoot string, pid int) error

// EnsureOptions configures EnsureDaemonWith. The zero value never replaces a
// daemon.
type EnsureOptions struct {
	// SelfVersion is this binary's release version.
	SelfVersion string
	// StopOlder stops an older daemon. Without it, no replacement happens.
	StopOlder OlderWriterStopper
}

// EnsureResult is what EnsureDaemonWith did.
type EnsureResult struct {
	// Socket is the socket path to publish, when the error is nil.
	Socket string
	// Replaced is the older daemon's lease record when this launch stopped it
	// and started its own version.
	Replaced *LeaseRecord
	// OlderHeldBy counts the launchers attached to an older daemon that this
	// launch left running because they hold it.
	OlderHeldBy int
}

// olderOwner returns the lease record of an older heartbeat-format daemon,
// or nil. The record must name the daemon that answered ping, on this host.
// A legacy writer.pid owner never qualifies.
func olderOwner(state LeaseState, ping PingResult, selfVersion string) *LeaseRecord {
	rec := state.Record
	if state.Status != LeaseHeld || rec == nil || !versionOlder(rec.Version, selfVersion) {
		return nil
	}
	if host, _ := os.Hostname(); rec.PID != ping.PID || rec.Hostname != host {
		return nil
	}
	return rec
}

// tryReplaceOlder stops the older daemon old and reports whether it did. It
// pings once more right before the stop and aborts when a launcher has
// attached since the first ping, or another daemon now answers.
//
// A window remains: a launcher may attach after this ping and before the
// stopper's SIGTERM, a span of one process-table read. That launcher then
// reaches the new daemon on the same socket path, held open by this launcher.
func tryReplaceOlder(ctx context.Context, client *ReadClient, projectRoot string, old *LeaseRecord, opts EnsureOptions) bool {
	if opts.StopOlder == nil || os.Getenv("WIPNOTE_NO_AUTO_WRITER") != "" {
		return false
	}
	ping, err := client.Ping(ctx)
	if err != nil || ping.AttachedPIDs != 0 || ping.PID != old.PID {
		return false
	}
	return opts.StopOlder(ctx, projectRoot, old.PID) == nil
}

// replaceAndAttach replaces the older daemon old when no launcher holds it,
// and otherwise attaches to it as before. Any failure before the stop keeps
// the older daemon and attaches to it. After the stop, the start path
// re-reads the lease, so it waits on any writer that took it meanwhile.
func replaceAndAttach(ctx context.Context, client *ReadClient, projectRoot, selfExe string,
	attachPID int, old *LeaseRecord, attached int, opts EnsureOptions) (EnsureResult, error) {
	if attached > 0 {
		socket, err := attachAndReturn(ctx, client, attachPID)
		return EnsureResult{Socket: socket, OlderHeldBy: attached}, err
	}
	if !tryReplaceOlder(ctx, client, projectRoot, old, opts) {
		socket, err := attachAndReturn(ctx, client, attachPID)
		return EnsureResult{Socket: socket}, err
	}
	socket, err := startAndAttach(ctx, client, projectRoot, selfExe, attachPID)
	if err != nil {
		return EnsureResult{}, err
	}
	return EnsureResult{Socket: socket, Replaced: old}, nil
}
