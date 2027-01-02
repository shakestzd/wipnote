package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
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
	return update(run, func(Session) (Session, error) {
		return startTurn(run, s, cl.dir, r.Pass, append([]string{bin}, append(args, brief)...))
	})
}

// startTurn starts the process that sends a turn and follows its stream. The turn
// is saved as pending first, so a crash in between leaves a turn with an unknown
// outcome and not the one before it. It runs inside update. An error means that
// no process started.
//
// The shell publishes the exit status last. All variable arguments stay positional.
func startTurn(run *runstore.RunFolder, before Session, dir string, pass cloudgate.Pass, argv []string) (Session, error) {
	if err := cloudgate.Admit(pass, argv); err != nil {
		return before, err
	}
	s := before
	s.State, s.Body, s.Process, s.Pending = StateRunning, "", "", ReasonSending
	s.ReportTurn++
	line := `umask 077; log=$1; status=$2; shift 2; "$@" >"$log"; echo "$?" >"$status"`
	words := []string{"-c", line, "sh", filepath.Join(run.Dir(), runstore.FileRawLog), filepath.Join(run.Dir(), runstore.FileCloudExit)}
	cmd := exec.Command("sh", append(words, argv...)...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Halt ends the whole group
	err := errors.Join(run.WriteFile(runstore.FileCloudExit, nil), run.WriteFile(runstore.FileRawLog, nil), save(run, s))
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		if before.State == "" {
			before.State, before.Reason = StateFailed, ReasonNoProcess
		}
		return before, errors.Join(err, save(run, before))
	}
	s.Process, _ = procid.Of(cmd.Process.Pid)
	go func() { _ = cmd.Wait() }()
	s.Pending = ""
	return s, nil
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
	return update(run, func(s Session) (Session, error) {
		if s.State != StateStarted {
			return s, ErrNotStarted
		}
		return startTurn(run, s, cloneFor(c.Store.Root()).dir+"-"+id, pass, []string{bin, "exec", "resume", "--cloud", "--json", s.SessionID, message})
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
		gone := s.Process != "" && !procid.Alive(s.Process) // before the status, which the process writes last
		status, ended, err := exitStatus(run)
		if err != nil {
			return s, err
		}
		raw, _, err := run.ReadFrom(runstore.FileRawLog, 0)
		if err != nil && !ended && !gone {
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
		if ended {
			return endTurn(run, s, raw, status, thread)
		}
		if gone {
			s.State, s.Reason, s.Pending = StateFailed, ReasonProcessGone, ""
		}
		return s, nil
	})
}

// endTurn reads the stream of a turn whose process ended.
func endTurn(run *runstore.RunFolder, s Session, raw []byte, status int, thread string) (Session, error) {
	var last struct{ Type string }
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	body := render.CodexLast(raw)
	s.Process, s.Pending = "", ""
	if status != 0 || thread == "" || thread != s.SessionID || json.Unmarshal(lines[len(lines)-1], &last) != nil || last.Type != "turn.completed" || body == "" {
		s.State, s.Reason = StateFailed, ReasonStream
		return s, nil
	}
	s.State, s.Body = StateStarted, body
	return s, errors.Join(saveReport(run, Report{s.turn(), body}), run.Finish(0, time.Now()))
}

// haltGrace is how long Halt waits before it kills.
const haltGrace = 2 * time.Second

// Halt implements Adapter: it ends the process group of a running turn, after it
// checked that the process is still the one that was started.
func (c *Codex) Halt(id string) (bool, error) {
	run, err := c.Store.Run(id)
	if err != nil {
		return false, err
	}
	halted := false
	_, err = update(run, func(s Session) (Session, error) {
		if s.State != StateRunning {
			return s, nil
		}
		if s.Process == "" {
			return s, errors.New("cloud: the local Codex process of this turn is not known")
		}
		if procid.Alive(s.Process) {
			if err := endGroup(s.Process); err != nil {
				return s, err
			}
			halted = true
		}
		s.State, s.Reason, s.Process, s.Pending = StateFailed, ReasonHalted, "", ""
		return s, nil
	})
	return halted, err
}

func endGroup(process string) error {
	head, _, _ := strings.Cut(process, "@")
	pid, err := strconv.Atoi(head)
	if err != nil || pid <= 1 {
		return fmt.Errorf("cloud: %q names no process", process)
	}
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("cloud: the local Codex process %d: %w", pid, err)
	}
	for end := time.Now().Add(haltGrace); syscall.Kill(-pid, 0) == nil && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL) // what ignored the first signal
	for end := time.Now().Add(haltGrace); procid.Alive(process); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			return fmt.Errorf("cloud: the local Codex process %d did not end", pid)
		}
	}
	return nil
}
