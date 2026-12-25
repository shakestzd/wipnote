package bgproc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/shakestzd/wipnote/core/daemon"
	"github.com/shakestzd/wipnote/observe/otel/collector"
)

// candidates lists every pid a wipnote lease or PID file names for root,
// one entry per pid (the first file to name it wins). The error joins every
// file that exists but could not be read. The list holds the others.
func candidates(root string) ([]Proc, error) {
	var out []Proc
	var errs []error
	seen := map[int]bool{}
	add := func(p Proc, err error) {
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Errorf("%s: %w", p.Source, err))
			}
			return
		}
		if p.PID > 0 && !seen[p.PID] {
			seen[p.PID] = true
			out = append(out, p)
		}
	}
	writer, err := readWriterLease(root)
	add(Proc{Kind: KindWriter, PID: writer.PID, Source: daemon.LeasePath(root)}, err)
	shared, err := collector.ReadSharedRecord(root)
	add(Proc{Kind: KindSharedCollector, PID: shared.PID, Port: shared.Port, Source: collector.SharedLeasePath(root)}, err)

	// ReadDir and not Glob: root may hold characters that a pattern reads
	// as syntax, such as the brackets in "project[1]".
	sessions := filepath.Join(root, ".wipnote", "sessions")
	dirs, err := os.ReadDir(sessions)
	add(Proc{Source: sessions}, err)
	for _, d := range dirs {
		f := filepath.Join(sessions, d.Name(), ".collector-pid")
		pid, _, _, err := collector.ReadCollectorPIDFile(f)
		if errors.Is(err, syscall.ENOTDIR) {
			continue // a file beside the session folders
		}
		add(Proc{
			Kind: KindSessionCollector, PID: pid, Port: collector.ReadCollectorPort(f),
			Session: d.Name(), Source: f,
		}, err)
	}
	return out, errors.Join(errs...)
}

// readWriterLease reads the writer lease record whether or not its heartbeat
// is fresh: a stale heartbeat on a live process is itself a symptom.
func readWriterLease(root string) (daemon.LeaseRecord, error) {
	var rec daemon.LeaseRecord
	data, err := os.ReadFile(daemon.LeasePath(root))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, err
	}
	if rec.PID <= 0 {
		return rec, errors.New("the lease has no pid")
	}
	return rec, nil
}

// probeWriter pings the writer's read socket. Three tries spread over the
// probe timeout keep one slow answer on a loaded host from reading as hung.
func probeWriter(ctx context.Context, root string, p *Proc, opts Options) {
	client := daemon.NewReadClient(root)
	var err error
	for i := 0; i < 3; i++ {
		pctx, cancel := context.WithTimeout(ctx, opts.ProbeTimeout/3)
		_, err = client.Ping(pctx)
		cancel()
		if err == nil || errors.Is(err, daemon.ErrReadUnsupported) {
			p.State, p.Reason = StateHealthy, "read socket answers"
			return
		}
	}
	if state := daemon.InspectLease(root); state.Status == daemon.LeaseFree {
		p.State, p.Reason = StateOrphaned, "lease heartbeat is stale and the read socket does not answer"
		return
	}
	p.State, p.Reason = StateHung, "holds the lease but the read socket does not answer: "+err.Error()
}

// probeCollector asks a collector's /healthz, and decides orphaning from the
// lease (shared) or the parent pid (per-session).
func probeCollector(root string, p *Proc, opts Options) {
	if p.Kind == KindSharedCollector {
		if rec, err := collector.ReadSharedRecord(root); err == nil && rec.PID != p.PID && collector.PIDAlive(rec.PID) {
			p.State, p.Reason = StateOrphaned, "superseded: the lease names another shared collector"
			return
		}
	} else if p.PPID == 1 {
		p.State, p.Reason = StateOrphaned, "its launcher exited"
		return
	}
	if p.Port == 0 {
		p.State, p.Reason = StateUnknown, "no recorded port to probe"
		return
	}
	h, err := collector.ProbeHealth(p.Port, opts.ProbeTimeout)
	switch {
	case err == nil && h.PID == p.PID:
		p.State, p.Reason = StateHealthy, "health endpoint answers"
	case err == nil:
		p.State, p.Reason = StateHung, "its port answers for another pid"
	case strings.Contains(err.Error(), "HTTP 404"):
		p.State, p.Reason = StateHealthy, "answers HTTP (older collector without /healthz)"
	default:
		p.State, p.Reason = StateHung, "health probe failed: "+err.Error()
	}
}
