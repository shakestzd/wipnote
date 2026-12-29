package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/observe/otel/collector"
)

// What the long-lived processes do when the project's store moves to the app
// store under them. Each resolved the store folder once, at its start.

// followMove points the collector at the app store once the project's store
// has moved there, and reports whether it did. It closes every open
// events.ndjson, carries what each file gained since the move's copy into the
// app store's copy, and takes the lease along. The next event of a session
// opens its file in the app store. The port does not change, so the sessions
// keep exporting.
func (s *sessionSinks) followMove() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := collector.MovedProjectDir(s.projectDir)
	if moved == s.projectDir {
		return false
	}
	for sid, e := range s.bySession {
		_ = e.snk.Close()
		delete(s.bySession, sid)
	}
	s.count.Store(0)
	folders, _ := oldStoreFolders(s.projectDir, ".wipnote", filepath.Join(s.projectDir, ".wipnote"))
	for sid := range s.started {
		rel := filepath.Join("sessions", sid, "events.ndjson")
		for _, folder := range folders {
			// A file that differs in more than a tail stays where it is.
			_, err := copyOrCompare(filepath.Join(folder, rel), filepath.Join(moved, ".wipnote", rel))
			if errors.Is(err, fs.ErrNotExist) {
				continue // --untrack renamed the folder this file is in
			}
			if err != nil {
				log.Printf("otel-collect --shared: carry %s to the app store: %v", rel, err)
			}
			break
		}
	}
	collector.AdoptSharedRecord(s.projectDir, moved)
	s.projectDir = moved
	return true
}

// dir is the project folder the collector writes under now.
func (s *sessionSinks) dir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projectDir
}

// storeMovedCheck is how often the writer daemon looks for a moved store. A
// variable so a test can shorten it.
var storeMovedCheck = 5 * time.Second

// stopWhenStoreMoves stops the writer daemon, through stop, once the store at
// wipnoteDir has moved to the app store. The daemon's lease, socket and read
// cache all sit in the folder it started with, so it cannot follow the store.
// It steps aside, releases its lease, and the next launch starts a daemon for
// the app store. Without this a launch waited for the lease until the daemon
// idled out.
func stopWhenStoreMoves(ctx context.Context, stop context.CancelFunc, wipnoteDir string) {
	go func() {
		ticker := time.NewTicker(storeMovedCheck)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if moved := paths.MovedStoreDir(wipnoteDir); moved != wipnoteDir {
					log.Printf("wipnote: the store moved to %s; this writer daemon stops", moved)
					stop()
					return
				}
			}
		}
	}()
}
