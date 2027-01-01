package cloud

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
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

// FollowUp implements Adapter: claude -p posts the message and exits.
func (c *Claude) FollowUp(ctx context.Context, runID, message string) error {
	run, err := c.Store.Run(runID)
	if err != nil {
		return err
	}
	_, err = update(run, func(s Session) (Session, error) {
		if s.ReportTurn > 0 {
			s.ReportTurn++
			heads, err := remoteHeads(ctx, projectOf(c.Store.Root()))
			if err != nil {
				return s, err
			}
			if heads[reportBranch(runID, s.ReportTurn)] != "" {
				return s, fmt.Errorf("cloud: report branch already exists")
			}
			message += reportInstruction(runID, s.ReportTurn)
		}
		if err := c.send(ctx, run.Dir(), runID, message, s); err != nil {
			return s, err
		}
		s.Body = ""
		return s, nil
	})
	return err
}

func (c *Claude) send(ctx context.Context, dir, runID, message string, s Session) error {
	if s.State != StateStarted {
		return fmt.Errorf("%w: run %s is %s", ErrNotStarted, runID, s.State)
	}
	if err := CheckText(message); err != nil {
		return err
	}
	bin, err := claudeBinary(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, orDefault(c.SendTimeout, DefaultSendTimeout))
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-p", message, "--cloud", s.SessionID)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out // a nil Stdin is the null device, so claude does not wait for it
	err = cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("cloud: the follow-up to %s did not end, and may have been sent: %w", s.SessionID, ctx.Err())
	}
	if err != nil {
		return fmt.Errorf("cloud: the follow-up to %s failed: %w", s.SessionID, err)
	}
	if !confirms(out.String(), s.SessionID) {
		return fmt.Errorf("cloud: claude ended with exit status 0 but did not confirm the follow-up to %s, and may have sent it", s.SessionID)
	}
	return nil
}
