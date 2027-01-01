package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/codex"
	"github.com/shakestzd/wipnote/internal/delegate/render"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/version"
)

// Codex keeps the streaming CLI alive after spawn returns.
type Codex struct{ Store *runstore.Store }

func codexBinary(ctx context.Context) (string, error) {
	bin, err := exec.LookPath("codex")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("codex --version: %w", err)
	}
	found := strings.TrimPrefix(strings.TrimSpace(string(out)), "codex-cli ")
	if !version.Parseable(found) || version.IsNewer("0.175.0", found) {
		return "", fmt.Errorf("cloud needs Codex 0.175.0 or later. Run npm install -g @openai/codex@latest")
	}
	return bin, nil
}

func (c *Codex) Start(ctx context.Context, r StartRequest) (Session, error) {
	if err := CheckText(r.Brief); err != nil {
		return Session{}, err
	}
	bin, err := codexBinary(ctx)
	if err != nil {
		return Session{}, err
	}
	if !runstore.ValidRunID(r.RunID) {
		return Session{}, errRecord
	}
	// A streaming turn can use its checkout until it ends. Never switch it underneath another turn.
	cl := cloneFor(c.Store.Root())
	cl.dir += "-" + r.RunID
	if err := cl.checkPlace(ctx, c.Store.Root(), r.ProjectDir); err != nil {
		return Session{}, err
	}
	run, commit, err := cl.begin(ctx, c.Store, r)
	if err != nil {
		return Session{}, err
	}
	brief := r.prompt(commit, false)
	if err := writeRunFiles(run, r.Branch, brief, runstore.HostNone); err != nil {
		return Session{}, err
	}
	args := []string{"exec", "--cloud", "--json"}
	if r.Environment != "" {
		args = append(args, "--env", r.Environment)
	}
	return update(run, func(Session) (Session, error) {
		return startTurn(run, Session{Branch: r.Branch, Commit: commit}, cl.dir, bin, append(args, brief))
	})
}

// The shell publishes the exit status last. All variable arguments stay positional.
func startTurn(run *runstore.RunFolder, s Session, dir, bin string, args []string) (Session, error) {
	if err := run.WriteFile(runstore.FileCloudExit, nil); err != nil {
		return s, err
	}
	line := `umask 077; log=$1; status=$2; shift 2; "$@" >"$log"; echo "$?" >"$status"`
	words := []string{"-c", line, "sh", filepath.Join(run.Dir(), runstore.FileRawLog), filepath.Join(run.Dir(), runstore.FileCloudExit), bin}
	cmd := exec.Command("sh", append(words, args...)...)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return s, err
	}
	go func() { _ = cmd.Wait() }()
	s.State, s.Body = StateRunning, ""
	return s, nil
}

func (c *Codex) FollowUp(ctx context.Context, id, message string) error {
	if err := CheckText(message); err != nil {
		return err
	}
	bin, err := codexBinary(ctx)
	if err != nil {
		return err
	}
	run, err := c.Store.Run(id)
	if err != nil {
		return err
	}
	_, err = update(run, func(s Session) (Session, error) {
		if s.State != StateStarted {
			return s, ErrNotStarted
		}
		return startTurn(run, s, cloneFor(c.Store.Root()).dir+"-"+id, bin, []string{"exec", "resume", "--cloud", "--json", s.SessionID, message})
	})
	return err
}

func (c *Codex) Look(ctx context.Context, id string) (Session, error) {
	run, err := c.Store.Run(id)
	if err != nil {
		return Session{}, err
	}
	return update(run, func(s Session) (Session, error) {
		if s.State != StateRunning {
			return s, nil
		}
		status, ended, err := exitStatus(run)
		if err != nil {
			return s, err
		}
		raw, _, err := run.ReadFrom(runstore.FileRawLog, 0)
		if err != nil && !ended {
			return s, nil
		}
		if err != nil {
			return s, err
		}
		thread := codex.ParseExecJSONL(raw).ThreadID
		if thread != "" && s.SessionID == "" {
			s.SessionID = thread
			s.URL = "https://chatgpt.com/codex"
		}
		if !ended {
			return s, nil
		}
		var last struct{ Type string }
		lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
		body := render.CodexLast(raw)
		if status != 0 || thread == "" || thread != s.SessionID || json.Unmarshal(lines[len(lines)-1], &last) != nil || last.Type != "turn.completed" || body == "" {
			s.State, s.Reason = StateFailed, ReasonStream
			return s, nil
		}
		s.State, s.Body = StateStarted, body
		return s, errors.Join(run.WriteFile(runstore.FileLastMD, []byte(body)), run.Finish(0, time.Now()))
	})
}
