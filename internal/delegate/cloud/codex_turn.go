package cloud

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/render"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// unsentStatus is the exit status of a turn whose process was never told to go.
const unsentStatus = 125

// turnLine runs a turn and publishes its exit status last. It waits for a line on
// its input first, and runs nothing when that ends without one. All variable
// arguments stay positional.
var turnLine = fmt.Sprintf(`umask 077; log=$1; status=$2; shift 2
if read -r go; then "$@" </dev/null >"$log"; code=$?; else code=%d; fi
echo "$code" >"$status"`, unsentStatus)

// startTurn sends a turn through a process and follows its stream. The process
// waits until its id is saved, so a crash at any point leaves either a turn that
// was not sent or one whose process is known. An error means that nothing was
// sent, and the record is the one from before. The caller holds the run's lock.
func startTurn(run *runstore.RunFolder, before Session, dir string, pass cloudgate.Pass, argv []string) (Session, error) {
	if err := cloudgate.Admit(pass, argv); err != nil {
		return before, err
	}
	s := before
	s.State, s.Reason, s.Body, s.Process, s.Pending = StateRunning, "", "", "", ReasonSending
	s.ReportTurn++
	s.Sent = time.Now().Unix()
	err := errors.Join(run.WriteFile(runstore.FileCloudExit, nil), run.WriteFile(runstore.FileRawLog, nil), save(run, s))
	if err == nil {
		err = sendHeld(run, &s, dir, argv)
	}
	if err != nil {
		if before.State == "" {
			before.State, before.Reason = StateFailed, ReasonNoProcess
		}
		return before, errors.Join(err, save(run, before))
	}
	return s, nil
}

// sendHeld starts the process of turn s, saves its id and lets it go. After an
// error the process has ended and ran nothing.
func sendHeld(run *runstore.RunFolder, s *Session, dir string, argv []string) error {
	words := []string{"-c", turnLine, "sh", filepath.Join(run.Dir(), runstore.FileRawLog), filepath.Join(run.Dir(), runstore.FileCloudExit)}
	cmd := exec.Command("sh", append(words, argv...)...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Halt ends the whole group
	hold, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	id, ok := procid.Of(cmd.Process.Pid)
	if !ok {
		err = errors.New("cloud: the system does not tell which process the turn has")
	} else {
		s.Process, s.Pending = id, ""
		err = save(run, *s)
	}
	if err == nil {
		_, err = io.WriteString(hold, "go\n")
	}
	_ = hold.Close()
	if err != nil {
		_ = cmd.Wait()
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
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
			s.State, s.Reason, s.Pending = StateFailed, ReasonNotSent, ""
			return s, nil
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
