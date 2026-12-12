package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/spf13/cobra"
)

func clipCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clip -- <command>",
		Short: "Run a command and pass on only the head and tail of a big output; the full output is kept in a file",
		Long: `Run a command, save its full stdout and stderr to .wipnote/clips/<id>.log,
and print the first and last lines plus a footer with the file's path when the
output is over the threshold (usage.clip_max_lines / usage.clip_max_bytes).
Smaller output passes through untouched. The exit code is the command's.

One argument runs through the user's shell ($SHELL when it is bash, zsh, sh,
dash or ksh, else bash), as Claude Code's Bash tool would; several run as the
program and its arguments.
The PreToolUse hook wraps known-noisy Bash commands in it (usage.clip_bash).`,
		// Plumbing: the PreToolUse hook writes it, agents need not learn it.
		Hidden: true,
		// The wrapped command's own flags must reach it untouched.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && args[0] == "--" {
				args = args[1:]
			} else if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}
			if len(args) == 0 {
				return fmt.Errorf("usage: wipnote clip -- <command>")
			}
			os.Exit(runClip(args))
			return nil
		},
	}
}

// runClip runs args under the clipper and returns the exit code to use.
func runClip(args []string) int {
	store, _ := findExistingWipnoteDir()
	projectDir := ""
	if store != "" {
		projectDir = filepath.Dir(store)
	}
	cfg := usage.LoadConfig(projectDir)
	cmd := clipCommand(args)
	cmd.Stdin = os.Stdin
	if !cfg.ClipBash {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return exitCodeOf(runForwardingSignals(cmd))
	}
	clipper, err := usage.NewClipper(clipDir(store), usage.LimitsFrom(cfg))
	if err != nil {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr // cannot keep a copy: do not clip
		return exitCodeOf(runForwardingSignals(cmd))
	}
	clipper.StreamTo(os.Stdout)               // head lines go out at once, so a kill still leaves them
	cmd.Stdout, cmd.Stderr = clipper, clipper // one writer keeps stdout and stderr in order
	code := exitCodeOf(runForwardingSignals(cmd))
	res := clipper.Finish(os.Stdout)
	recordClip(store, strings.Join(args, " "), cfg, res)
	return code
}

func clipCommand(args []string) *exec.Cmd {
	if len(args) > 1 {
		return exec.Command(args[0], args[1:]...)
	}
	return exec.Command(clipShell(), "-c", args[0])
}

// clipShell is the shell that runs a one-string command: the user's own, so
// globs and builtins mean what they mean in Claude Code's Bash tool, when it
// is one that takes -c the POSIX way.
func clipShell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		switch filepath.Base(sh) {
		case "bash", "zsh", "sh", "dash", "ksh":
			if _, err := exec.LookPath(sh); err == nil {
				return sh
			}
		}
	}
	if _, err := exec.LookPath("bash"); err == nil {
		return "bash"
	}
	return "sh"
}

func clipDir(store string) string {
	if store == "" {
		// Per user, so another account cannot read or prune these logs.
		return filepath.Join(os.TempDir(), "wipnote-clips-"+strconv.Itoa(os.Getuid()))
	}
	return filepath.Join(store, "clips")
}

// runForwardingSignals runs cmd and passes an interrupt or termination on to
// it, so the clipper still writes its summary when the command is stopped.
func runForwardingSignals(cmd *exec.Cmd) error {
	// A grandchild that outlives the command can hold the output pipe open;
	// stop waiting for it soon after the command itself has exited.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(cmd.Stderr, "wipnote clip: %v\n", err)
		return err
	}
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case s := <-sigs:
			_ = cmd.Process.Signal(s)
		case err := <-done:
			return err
		}
	}
}

// exitCodeOf maps a run error to the shell's exit code convention.
func exitCodeOf(err error) int {
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return 0 // ErrWaitDelay: the command succeeded, a leftover child held its output open
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	if errors.Is(err, exec.ErrNotFound) {
		return 127
	}
	return 126
}

// recordClip logs what the clipper did, under the allowlist prefix that
// matched, so the noisy-command list can grow from evidence.
func recordClip(store, command string, cfg usage.Config, res usage.ClipResult) {
	subject, ok := usage.ShouldClip(command, cfg.ClipCommands)
	if !ok {
		if f := strings.Fields(command); len(f) > 0 {
			subject = f[0]
		}
	}
	a := usage.Action{Session: os.Getenv("WIPNOTE_SESSION_ID"), Kind: usage.ActionClipPass, Subject: subject}
	if res.Clipped {
		a.Kind, a.SavedChars, a.Path = usage.ActionClip, res.SavedBytes, res.Path
	}
	usage.RecordAction(store, a)
}
