package cloud

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

// sentTo is a line of claude's answer that names the session it wrote to.
var sentTo = regexp.MustCompile(`(?m)^(?:Session ID: *|View: *https://claude\.ai/code/)([^\s?]*)(?:\?\S*)?\s*$`)

// confirms reports whether claude says that it sent the message to session id,
// and names no other session.
func confirms(out, id string) bool {
	named := sentTo.FindAllStringSubmatch(out, -1)
	for _, m := range named {
		if m[1] != id {
			return false
		}
	}
	return named != nil && strings.Contains(out, "Sent to cloud session.")
}

// FollowUp implements Adapter: claude -p posts the message and exits. The turn is
// saved as pending before that, and only claude's confirmation or the turn's
// report (ReportReady) settles it.
func (c *Claude) FollowUp(ctx context.Context, runID, message string, pass cloudgate.Pass) (Session, error) {
	if err := CheckText(message); err != nil {
		return Session{}, err
	}
	run, err := c.Store.Run(runID)
	if err != nil {
		return Session{}, err
	}
	bin, err := claudeBinary(ctx)
	if err != nil {
		return Session{}, err
	}
	return update(run, func(before Session) (Session, error) {
		if before.State != StateStarted {
			return before, fmt.Errorf("%w: run %s is %s", ErrNotStarted, runID, before.State)
		}
		s := before
		s.Pending, s.Body = ReasonSending, ""
		if s.ReportTurn > 0 {
			next, err := c.nextTurn(ctx, runID, s.ReportTurn)
			if err != nil {
				return before, err
			}
			s.ReportTurn = next
			message += reportInstruction(runID, next)
		}
		if err := save(run, s); err != nil {
			return before, err
		}
		if s.Pending, err = c.send(ctx, run.Dir(), pass, []string{bin, "-p", message, "--cloud", s.SessionID}); err != nil {
			return before, errors.Join(err, save(run, before))
		}
		return s, nil
	})
}

// nextTurn is the first number after turn whose report branch is free.
func (c *Claude) nextTurn(ctx context.Context, runID string, turn int) (int, error) {
	heads, err := remoteHeads(ctx, projectOf(c.Store.Root()))
	if err != nil {
		return 0, err
	}
	for turn++; heads[reportBranch(runID, turn)] != ""; turn++ {
	}
	return turn, nil
}

// Halt implements Adapter. No local process follows a Claude turn.
func (c *Claude) Halt(string) (bool, error) { return false, nil }

// send posts the message. An error means that claude did not run. Otherwise the
// reason is empty when claude confirmed the message, and says why it is unknown
// whether the message was sent when it did not.
func (c *Claude) send(ctx context.Context, dir string, pass cloudgate.Pass, argv []string) (Reason, error) {
	if err := cloudgate.Admit(pass, argv); err != nil {
		return "", err
	}
	sessionID := argv[len(argv)-1]
	ctx, cancel := context.WithTimeout(ctx, orDefault(c.SendTimeout, DefaultSendTimeout))
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out // a nil Stdin is the null device, so claude does not wait for it
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("cloud: the follow-up to %s was not sent: %w", sessionID, err)
	}
	err := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return ReasonSendCut, nil
	case err != nil:
		return ReasonSendExit, nil
	case !confirms(out.String(), sessionID):
		return ReasonSendUnconfirmed, nil
	}
	return "", nil
}
