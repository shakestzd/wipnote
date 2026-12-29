package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/observe/otel/collector"
	"github.com/shakestzd/wipnote/observe/otel/sink/ndjson"
)

// Tests for the long-lived processes that follow a moved store.

// appendStartEvent appends one line to a session's events.ndjson.
func appendStartEvent(t *testing.T, snk *ndjson.Sink) {
	t.Helper()
	if err := writeCollectorStartEvent(snk, "sess-1", 4318); err != nil {
		t.Fatal(err)
	}
	if err := snk.Flush(); err != nil {
		t.Fatal(err)
	}
}

// writeSharedLease records this process as the project's shared collector.
func writeSharedLease(t *testing.T, code string) {
	t.Helper()
	lease, err := json.Marshal(collector.SharedRecord{PID: os.Getpid(), Port: 4318, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(collector.SharedLeasePath(code), lease, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A collector that started before the move carries each file's tail into the
// app store, then writes there. Its lease is in the app store already.
func TestSharedCollector_FollowsAMovedStore(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	writeSharedLease(t, p.code)
	sinks := newSessionSinks(p.code, 4318)
	t.Cleanup(sinks.closeAll)
	rel := filepath.Join(".wipnote", "sessions", "sess-1", "events.ndjson")
	snk, err := sinks.get("sess-1") // writes the start event
	if err != nil {
		t.Fatal(err)
	}
	if sinks.followMove() {
		t.Fatal("the collector followed a store that had not moved")
	}
	var out bytes.Buffer
	mustMove(t, &out, false) // the move copies the file as it is now
	root := paths.ShadowRootFor(p.code)
	if rec, rerr := collector.ReadSharedRecord(root); rerr != nil || rec.PID != os.Getpid() {
		t.Errorf("the move did not take the collector's lease to the app store: %+v %v", rec, rerr)
	}
	appendStartEvent(t, snk)                                                                                                                 // a tail the copy lacks
	if err := os.Rename(filepath.Join(p.code, ".wipnote"), filepath.Join(p.code, ".wipnote.moved-20260102T030405.000000000Z")); err != nil { // as --untrack does
		t.Fatal(err)
	}
	if !sinks.followMove() {
		t.Fatalf("the collector did not follow the moved store:\n%s", out.String())
	}
	oldFile := filepath.Join(p.code, ".wipnote.moved-20260102T030405.000000000Z/sessions/sess-1/events.ndjson")
	old := mustRead(t, oldFile)
	if got := mustRead(t, filepath.Join(root, rel)); got != old || strings.Count(got, "\n") != 2 {
		t.Errorf("the app store's copy lacks the tail: %d line(s), the old file has %d", strings.Count(got, "\n"), strings.Count(old, "\n"))
	}
	if snk, err = sinks.get("sess-1"); err != nil {
		t.Fatal(err)
	}
	appendStartEvent(t, snk)
	if got := mustRead(t, filepath.Join(root, rel)); strings.Count(got, "\n") != 3 {
		t.Errorf("an event after the switch did not reach the app store: %d line(s)", strings.Count(got, "\n"))
	}
	if now := mustRead(t, oldFile); now != old {
		t.Error("the collector wrote to the old folder after the switch")
	}
}

// A writer daemon whose store moves stops within one check.
func TestWriterDaemon_StopsWhenItsStoreMoves(t *testing.T) {
	p := inRepoStoreProject(t)
	extGit(t, p.code, "stash", "-q")
	old := storeMovedCheck
	storeMovedCheck = 20 * time.Millisecond
	t.Cleanup(func() { storeMovedCheck = old })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopWhenStoreMoves(ctx, cancel, filepath.Join(p.code, ".wipnote"))
	select {
	case <-ctx.Done():
		t.Fatal("the daemon stopped before the store moved")
	case <-time.After(150 * time.Millisecond):
	}
	var out bytes.Buffer
	mustMove(t, &out, false)
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("the daemon still runs after its store moved:\n%s", out.String())
	}
	// A daemon that serves the app store keeps running.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	stopWhenStoreMoves(ctx2, cancel2, filepath.Join(paths.ShadowRootFor(p.code), ".wipnote"))
	select {
	case <-ctx2.Done():
		t.Error("a daemon for the app store stopped")
	case <-time.After(150 * time.Millisecond):
	}
}
