package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// newCloudService gives the cloud service what only this package has: the work
// item's commit links and the gh runner.
func newCloudService(d session.Deps) *cloud.Service {
	dir := filepath.Dir(d.Store.Root())
	root := paths.CodeRoot(filepath.Dir(dir))
	svc := cloud.NewService(d)
	svc.GitHub = delegateGHRunner(root)
	svc.Link = func(workItem string, commits []string) error { return linkCloudCommits(dir, root, workItem, commits) }
	return svc
}

// openCloudService is newCloudService for the project of the working directory,
// with its store.
func openCloudService() (*cloud.Service, string, error) {
	dir, err := findWipnoteDir()
	if err != nil {
		return nil, "", err
	}
	d, _, err := delegateSessionDeps(dir)
	if err != nil {
		return nil, "", err
	}
	return newCloudService(d), dir, nil
}

// watchSignals lets a command that waits for a cloud run clean up. The first
// signal ends the wait, the second the cleanup, and a third one the process.
func watchSignals(parent context.Context, svc *cloud.Service) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	abort := make(chan struct{})
	svc.Abort = abort
	got := make(chan os.Signal, 2)
	signal.Notify(got, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // nohup
		signal.Notify(got, syscall.SIGHUP)
	}
	done := make(chan struct{})
	go func() {
		for _, stop := range []func(){cancel, func() { close(abort) }} {
			select {
			case <-got:
				stop()
			case <-done:
				return
			}
		}
		signal.Stop(got)
	}()
	return ctx, func() {
		signal.Stop(got)
		close(done)
		cancel()
	}
}

func linkCloudCommits(dir, root, id string, commits []string) error {
	p, err := workitem.Open(dir, "claude-code")
	if err != nil {
		return err
	}
	defer p.Close()
	node, err := htmlparse.ParseFile(workitem.NodePath(dir, id))
	if err != nil {
		return err
	}
	col := resolveCollection(p, id)
	if col == nil {
		return fmt.Errorf("unknown item %s", id)
	}
	for _, sha := range commits {
		if _, _, _, err = writeCommitEdge(col, node, id, root, sha); err != nil {
			return err
		}
	}
	return nil
}
