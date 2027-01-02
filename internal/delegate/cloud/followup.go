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
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// sentTo is a line of claude's answer that names the session it wrote to.
var sentTo = regexp.MustCompile(`(?m)^(?:Session ID: *|View: *` + regexp.QuoteMeta(sessionLink) + `)([^\s?]*)(?:\?\S*)?\s*$`)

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
// report (ReportReady) settles it. The record's lock is free while the message goes
// out. Service.Send lets one turn out at a time.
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
	before, err := load(run)
	if err != nil {
		return before, err
	}
	if before.State != StateStarted {
		return before, fmt.Errorf("%w: run %s is %s", ErrNotStarted, runID, before.State)
	}
	turn := before.ReportTurn
	if turn > 0 {
		if turn, err = c.nextTurn(ctx, runID, turn); err != nil {
			return before, err
		}
		message += reportInstruction(runID, turn)
	}
	before, s, err := openTurn(run, turn)
	if err != nil {
		return before, err
	}
	pending, sendErr := c.send(ctx, run.Dir(), pass, []string{bin, "-p", message, "--cloud", s.SessionID})
	s, err = update(run, func(now Session) (Session, error) {
		switch {
		case now.ReportTurn != s.ReportTurn || now.Sent != s.Sent:
			return now, nil // a later turn holds
		case sendErr != nil:
			return before, nil
		case now.Pending == ReasonSending: // else the turn's report settled it
			now.Pending = pending
		}
		return now, nil
	})
	return s, errors.Join(sendErr, err)
}

// openTurn saves the next turn as pending and returns the record from before too.
func openTurn(run *runstore.RunFolder, turn int) (before, s Session, err error) {
	s, err = update(run, func(now Session) (Session, error) {
		before = now
		if now.State != StateStarted {
			return now, ErrNotStarted
		}
		now.Pending, now.Body, now.ReportTurn, now.Sent = ReasonSending, "", turn, time.Now().Unix()
		return now, nil
	})
	return before, s, err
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
