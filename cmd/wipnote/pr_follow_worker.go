package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/prfollow"
)

// prWorker runs each task as one recorded, headless claude -p run. env is what
// keeps its git from pushing and its gh signed out (prfollow.WorkerEnv).
type prWorker struct {
	store, dir, item string
	env              []string
	host             string // the pull request's host, or empty for a local repository
	errOut           io.Writer
	say              func(string)
}

// prWorkerSettings turn Claude's sandbox on where the computer has one, and
// close the pull request's host to it. A build may write to its caches and
// temporary files. The person's own settings can hold a login under env, so
// the names are set empty here too.
func prWorkerSettings(host string) string {
	type object = map[string]any
	writable := []string{os.TempDir()}
	if cache, err := os.UserCacheDir(); err == nil {
		writable = append(writable, cache)
	}
	sandbox := object{"enabled": true, "filesystem": object{"allowWrite": writable}}
	if host != "" {
		sandbox["network"] = object{"deniedDomains": []string{host, "*." + host}}
	}
	logins := object{}
	for _, name := range prfollow.LoginVars {
		logins[name] = ""
	}
	text, _ := json.Marshal(object{"sandbox": sandbox, "env": logins}) // plain strings always marshal
	return string(text)
}

// prWorkerArgv is the worker's command. It gets no MCP server, because one can
// be signed in to GitHub. The brief comes after --, so its text is never read
// as an option.
func prWorkerArgv(task prfollow.Task, session, host string) []string {
	how := "--session-id"
	if task.Session != "" {
		how = "--resume"
	}
	return []string{"claude", "-p", how, session, "--permission-mode", yoloDefaultPermissionMode,
		"--settings", prWorkerSettings(host), "--strict-mcp-config", "--", task.Brief}
}

// Run implements prfollow.Worker.
func (w *prWorker) Run(ctx context.Context, task prfollow.Task) (prfollow.Answer, error) {
	session := task.Session
	if session == "" {
		session = uuid.NewString()
	}
	projectDir := filepath.Dir(w.store)
	runs, err := runstore.New(projectDir)
	if err != nil {
		return prfollow.Answer{}, err
	}
	var folder *runstore.RunFolder
	res, err := oneshot.Run(ctx, oneshot.Options{
		Argv: prWorkerArgv(task, session, w.host), Env: w.env, Label: "pr follow", WorkItem: w.item, CallerSession: hooks.EnvSessionID(""),
		NoPane: true, Cwd: w.dir, Root: projectDir, Settings: oneshot.LoadSettings(projectDir, w.errOut),
		Store: runs, Ledger: delegationledger.NewStore(w.store), Stdout: io.Discard, Stderr: w.errOut,
		OnRun: func(rf *runstore.RunFolder) {
			folder = rf
			w.say("worker run " + rf.ID() + ": wipnote delegate view " + rf.ID())
		},
	})
	if err != nil {
		return prfollow.Answer{}, err
	}
	if res.Exit != 0 {
		return prfollow.Answer{}, fmt.Errorf("claude exited %d in run %s", res.Exit, res.RunID)
	}
	last, _, err := folder.ReadFrom(runstore.FileLastMD, 0)
	verdict, reason := prfollow.ParseAnswer(string(last))
	return prfollow.Answer{Verdict: verdict, Reason: reason, Session: session}, err
}
