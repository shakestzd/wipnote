package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// The mailbox verbs (plan-28b4a7f6 slice 11): send, wait, result and
// questions run in the caller; inbox runs in the worker.

// delegateSessionVerb runs fn with the session verbs' deps.
func delegateSessionVerb(fn func(session.Deps) error) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	d, _, err := delegateSessionDeps(wipnoteDir)
	if err != nil {
		return err
	}
	return fn(d)
}

func delegateSendCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "send NAME [TEXT | --file PATH|-]",
		Short: "Give a live worker a task: an inbox file, then a herdr hint",
		Long: `Writes the task to the worker's inbox first, with a preamble naming its result
file (outbox/<task>-result.json) and question files (outbox/<task>-q<n>.json),
then types it with herdr agent prompt as a hint. The inbox is authoritative: a
hint that fails leaves the task there, and the worker's delegate inbox shows it.
Refused, writing nothing, unless the worker accepts input and its input line
holds no draft (a grey next-prompt suggestion reads as empty). Prints
{run, name, task, turn, hinted, hint_error}.

A cloud worker gets the text as its next turn, and the output is {run, name,
turn, status, detail}. Status unknown means that the message may have been sent:
the worker's next report settles it.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			text := ""
			if len(args) == 2 {
				text = args[1]
			}
			return delegateSessionVerb(func(d session.Deps) error {
				row, remote, err := newCloudService(d).Find(args[0])
				if err != nil {
					return err
				}
				text, err := readWorkerBrief(cmd, text, file, remote)
				if err != nil {
					return err
				}
				if text == "" {
					return errors.New("delegate send: no task text (pass TEXT or --file)")
				}
				if remote {
					return sendCloud(cmd, d, row, text)
				}
				sent, err := session.Send(cmd.Context(), d, args[0], text)
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), sent)
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "read the task from a file (- for stdin)")
	return cmd
}

// delegateWaitExit ends the process with wait's non-zero status; tests
// replace it.
var delegateWaitExit = os.Exit

// waitExitHelp is the exit status of wait and watch, in the help of both.
var waitExitHelp = fmt.Sprintf(`%d for a timeout (which changes no claim), %d for gone (the worker is lost),
%d for blocked (the worker waits at a dialog in its pane), %d for not_started,
%d for unknown, 0 for every other outcome, 1 for an error.`,
	session.TimeoutExit, session.GoneExit, session.BlockedExit, session.NotStartedExit, session.UnknownExit)

func delegateWaitCmd() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "wait NAME --timeout D",
		Short: "Block until a worker's durable signal or the timeout",
		Long: `Settles on durable signals only: the current task's result file (even with
silent hooks or a turn stuck at working), a stop (at once), a lost pane, a
pending question (hook or outbox q-file), or the Stop hook's turn-ended signal
for the current task (an older turn's never counts). herdr state and the input
line are never read as done. Polls at most twice a second and writes no run
state. Prints {run, name, turn, outcome, task, detail, asks}: outcome is ready,
done, asks, idle_no_result, idle_shell, blocked, timeout, gone, stopped,
not_started or unknown (a cloud worker may have got its message or not, and no
report came for ` + fmt.Sprintf("%.0f minutes", cloud.PendingAge.Minutes()) + `).

A NAME whose start is queued (spawn --queue) waits for the start and then for
the worker, within the one --timeout. Until the worker starts the payload has
queue (the request's id) and an empty run, also when it ends as timeout. The
name is resolved once and the wait then follows that request, not another
request or worker of the same name. A start that stopped or was cancelled
ends the wait as not_started, with the reason in detail. While it runs, wait
drains the spawn queue about every 20 seconds, so a queued start begins when
the load falls.

--timeout is required. Exit status:
` + waitExitHelp,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("timeout") {
				return session.ErrNoTimeout
			}
			code, err := runDelegateWait(cmd, args[0], timeout)
			if err == nil && code != 0 {
				delegateWaitExit(code)
			}
			return err
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "how long to wait (required)")
	return cmd
}

// runDelegateWait waits, prints the payload and returns the exit status.
func runDelegateWait(cmd *cobra.Command, name string, timeout time.Duration) (int, error) {
	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	code, drainer, deadline := 0, newQueueDrainer(cmd), time.Now().Add(timeout)
	err := delegateSessionVerb(func(d session.Deps) error {
		res, err := session.Wait(ctx, d, name, drainer.waitOptions(timeout))
		if err != nil {
			return err
		}
		code = res.ExitCode()
		if err := writeJSON(cmd.OutOrStdout(), res); err != nil {
			return err
		}
		if err := session.AckWait(d, res); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "Warning: a later watch can repeat this result: %v\n", err)
		}
		return nil
	})
	drainer.drainBefore(ctx, deadline)
	return code, err
}

func delegateResultCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "result NAME",
		Short: "Print the newest result file a worker wrote",
		Long: `Prints the newest outbox result file's body and the task it answers, whatever
the worker's state, or {"result": "none"}. Prints {run, name, result, task,
body, created}, plus questions_filed (ids) when it filed the worker's
delegate reply --ask and AskUserQuestion questions as question records on its
work item (once each; permission prompts are not filed) and a warning when it
could not.

For a cloud worker it prints the newest reply, those of earlier turns, commits,
strays and CI, and leaves the worker open. A failed worker's commits are printed
too, with exit status 1.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return delegateSessionVerb(func(d session.Deps) error {
				if ok, err := cloudVerb(cmd, d, "result", args[0]); ok || err != nil {
					return err
				}
				r, err := session.Result(d, args[0])
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), withFiledAsks(d, args[0], r))
			})
		},
	}
}

// resultWithAsks is result's payload plus the worker questions it filed.
type resultWithAsks struct {
	session.ResultOut
	QuestionsFiled    []string `json:"questions_filed,omitempty"`
	QuestionsAnswered []string `json:"questions_answered,omitempty"`
	Warning           string   `json:"warning,omitempty"`
}

// withFiledAsks files the run's worker questions on its item (once), records
// answers that arrived since an earlier filing, and adds both id lists to the
// payload. A filing failure is a warning: the result still
// prints.
func withFiledAsks(d session.Deps, name string, r session.ResultOut) resultWithAsks {
	out := resultWithAsks{ResultOut: r}
	asks, err := session.RunAsks(d, name)
	if err == nil {
		var f filedAsks
		if f, err = fileWorkerAsks(name, asks); err == nil {
			out.QuestionsFiled, out.QuestionsAnswered, out.Warning = f.Filed, f.Answered, f.Warning
		}
	}
	if err != nil {
		out.Warning = "worker questions were not filed: " + err.Error()
	}
	return out
}

func delegateQuestionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "questions NAME",
		Short: "List a worker's pending questions",
		Long: `Prints the pending AskUserQuestion and PermissionRequest calls the worker's
hooks recorded, and its current task's unanswered outbox question files
(<task>-q<n>.json, listed even when the hooks are silent), as JSON rows
{id, kind, task, tool, text, options}. Answered ones are dropped. Answer one
with delegate answer NAME ID TEXT.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return delegateSessionVerb(func(d session.Deps) error {
				qs, err := session.Questions(d, args[0])
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), qs)
			})
		},
	}
}

func delegateInboxCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "inbox",
		Short: "In a worker: read your own mailbox",
		Long: `Runs inside a delegate worker. Reads the inbox of the run named by
WIPNOTE_DELEGATE_RUN, including tasks whose herdr hint was lost (lost: true),
as JSON rows {id, seq, type, from, turn, created, hinted, acked, lost, body}.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			run := os.Getenv(session.RunEnv)
			if run == "" {
				return fmt.Errorf("delegate inbox: %s is not set; inbox runs inside a delegate worker", session.RunEnv)
			}
			return delegateSessionVerb(func(d session.Deps) error {
				rows, err := session.Inbox(d, run)
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), rows)
			})
		},
	}
}
