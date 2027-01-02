package cloud

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/version"
)

// MinCodexVersion is the first Codex that wipnote starts a cloud turn with.
const MinCodexVersion = "0.175.0"

// Codex keeps the streaming CLI alive after spawn returns.
type Codex struct{ Store *runstore.Store }

// clone is the run's own clone, which its start and every later turn use.
func (c *Codex) clone(id string) clone {
	cl := cloneFor(c.Store.Root())
	cl.dir += "-" + id
	return cl
}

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
	if !version.Parseable(found) || version.IsNewer(MinCodexVersion, found) {
		return "", fmt.Errorf("cloud needs Codex %s or later. Run npm install -g @openai/codex@latest", MinCodexVersion)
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
	cl := c.clone(r.RunID)
	if err := cl.checkPlace(ctx, c.Store.Root(), r.ProjectDir); err != nil {
		return Session{}, err
	}
	run, s, err := cl.begin(ctx, c.Store, r)
	if err != nil {
		return Session{}, err
	}
	brief := r.prompt(s.Commit, false)
	if err := writeRunFiles(run, r.Branch, brief, runstore.HostNone); err != nil {
		return Session{}, err
	}
	args := []string{"exec", "--cloud", "--json"}
	if r.Environment != "" {
		args = append(args, "--env", r.Environment)
	}
	return withRecord(run, func(Session) (Session, error) {
		return startTurn(run, s, cl.dir, r.Pass, append([]string{bin}, append(args, brief)...))
	})
}

func (c *Codex) FollowUp(ctx context.Context, id, message string, pass cloudgate.Pass) (Session, error) {
	if err := CheckText(message); err != nil {
		return Session{}, err
	}
	bin, err := codexBinary(ctx)
	if err != nil {
		return Session{}, err
	}
	run, err := c.Store.Run(id)
	if err != nil {
		return Session{}, err
	}
	return withRecord(run, func(s Session) (Session, error) {
		switch {
		case s.State == StateRunning:
			return s, ErrBusy
		case s.SessionID == "": // a failed turn leaves the session, and the next one can use it
			return s, ErrNotStarted
		}
		return startTurn(run, s, c.clone(id).dir, pass, []string{bin, "exec", "resume", "--cloud", "--json", s.SessionID, message})
	})
}

func (c *Codex) Look(_ context.Context, id string) (Session, error) {
	run, err := c.Store.Run(id)
	if err != nil {
		return Session{}, err
	}
	return update(run, func(s Session) (Session, error) {
		if s.State != StateRunning {
			return s, nil
		}
		// No turn is sent before its process is saved, so one without a process never was.
		gone := !procid.Alive(s.Process) // before the status, which the process writes last
		status, ended, err := exitStatus(run)
		if err != nil {
			return s, err
		}
		raw, _, err := run.ReadFrom(runstore.FileRawLog, 0)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return s, err
		}
		if len(raw) == 0 && ((ended && status == unsentStatus) || (!ended && s.Process == "")) {
			s.State, s.Reason, s.Process, s.Pending = StateFailed, ReasonNotSent, "", ""
			return s, nil
		}
		thread := codex.ParseExecJSONL(raw).ThreadID
		if thread != "" && s.SessionID == "" {
			s.SessionID = thread
			s.URL = codexPage
		}
		if ended {
			return endTurn(run, s, raw, status, thread)
		}
		if gone {
			s.State, s.Reason, s.Pending = StateFailed, ReasonProcessGone, ""
			s.Process = ""
		}
		return s, nil
	})
}
