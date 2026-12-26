package herdr

// OpenTab gives a person a new tab with a program in it, beside the terminal
// they are in. It is not a worker's placement: the tab is never the workers
// tab, it is shown at once, and nothing here is recorded as a delegate run.
//
// Environment, read from upstream's docs and from live terminals on herdr-app
// 0.1.21 and hc 0.1.23: the app runs an argv in the person's interactive login
// shell, so their PATH applies, and core does not forward the caller's
// environment. Terminals the app made have no parent and die_with_parent
// false, so they outlive the caller. UNVERIFIED: a real tab.new call.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// TabSpec is the tab to open. Key makes the tab's id unique under hc.
type TabSpec struct {
	Name string
	Key  string
	Cwd  string
	Argv []string
}

var errNoSpace = errors.New("this terminal is in no herdr space, so a new tab would not be shown")

// ErrTabUncertain: the call ended without saying whether the tab was made. The
// tab may be open, or may still open.
var ErrTabUncertain = errors.New("the new tab may have opened")

// tabNewCall bounds one tab.new.
var tabNewCall = 10 * time.Second

// OpenTab opens spec in the caller's space and returns the new terminal (hc)
// or pane (herdr TUI). An error that is not ErrTabUncertain means no tab was
// made. With the Herdr app on PATH only the app is asked: a
// call that failed or timed out may still have made the tab, so trying hc
// after it could open two.
func OpenTab(ctx context.Context, env Env, spec TabSpec) (string, error) {
	if !env.InHerdr {
		return "", ErrNotInHerdr
	}
	client := NewClient(env, 0)
	space, err := client.CallerWorkspace(ctx)
	if err != nil {
		return "", err
	}
	if space == "" {
		return "", errNoSpace
	}
	if env.Core {
		if app, err := exec.LookPath("herdr-app"); err == nil {
			return appTab(ctx, app, space, spec)
		}
	}
	return shellTab(ctx, client, space, spec)
}

// appTab asks the app for the tab. The app shows it at once.
func appTab(ctx context.Context, app, space string, spec TabSpec) (string, error) {
	args, err := json.Marshal(map[string]any{"name": spec.Name, "space": space, "folder": spec.Cwd, "argv": spec.Argv, "focus": true})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, tabNewCall)
	defer cancel()
	out, err := exec.CommandContext(ctx, app, "do", "tab.new", string(args)).Output()
	var r struct {
		Terminal string `json:"terminal"`
		Error    string `json:"error"`
	}
	badReply := json.Unmarshal(out, &r)
	switch {
	case badReply == nil && r.Error != "":
		return "", errors.New("herdr-app: " + r.Error)
	case ctx.Err() != nil:
		return "", fmt.Errorf("%w: herdr-app tab.new: %w", ErrTabUncertain, ErrTimeout)
	case err != nil:
		return "", fmt.Errorf("%w: herdr-app tab.new: %w", ErrTabUncertain, err)
	case badReply != nil || r.Terminal == "":
		return "", fmt.Errorf("%w: herdr-app tab.new: %w", ErrTabUncertain, ErrBadReply)
	}
	return r.Terminal, nil
}

// shellTab makes the tab with a shell in it and types the command there, as a
// delegate worker is started. A tab whose command could not be typed is closed.
func shellTab(ctx context.Context, client Client, space string, spec TabSpec) (string, error) {
	tab, pane, err := client.TabCreate(WithWorkersKey(ctx, spec.Key), space, spec.Name, spec.Cwd)
	if err != nil {
		if refused(err) {
			return "", err
		}
		return "", fmt.Errorf("%w: %w", ErrTabUncertain, err)
	}
	if err := client.Run(ctx, pane, shellLine(spec.Argv)); err != nil {
		cerr := client.Close(context.WithoutCancel(ctx), pane)
		if cerr != nil && !IsAbsent(cerr) {
			return "", fmt.Errorf("%w: %w, and closing it failed: %w", ErrTabUncertain, err, cerr)
		}
		if !refused(err) {
			// The command may have started before the tab closed, and it takes the
			// handoff and the held prompt at once. A caller must not give them out again.
			return "", fmt.Errorf("%w: %w, and the tab was closed", ErrTabUncertain, err)
		}
		return "", err
	}
	if tui, ok := client.(*CLI); ok {
		_ = tui.call(ctx, nil, "tab", "focus", string(tab)) // best effort: the tab is open either way
	}
	return string(pane), nil
}

// refused reports whether err proves that hc or herdr made nothing: it never
// ran, or it gave its own reason. A bare exit status or a server-side timeout
// proves nothing.
func refused(err error) bool {
	if errors.Is(err, ErrAbsent) || errors.Is(err, ErrNotInHerdr) {
		return true
	}
	var he *Error
	return errors.As(err, &he) && he.Code != CodeOther && he.Code != "timeout" && !strings.HasPrefix(he.Code, "exit_")
}

// shellLine quotes argv for a POSIX shell.
func shellLine(argv []string) string {
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = usage.ShellQuote(a)
	}
	return strings.Join(quoted, " ")
}
