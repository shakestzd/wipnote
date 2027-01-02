package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/cloud"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/oneshot"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/gate"
)

// delegateRunExit ends the process with the tool's exit status; tests
// replace it.
var delegateRunExit = os.Exit

// delegateRunLong is delegate run's help.
const delegateRunLong = `Runs one tool call (codex exec or review, claude -p, agy -p, ccx task) as a recorded
delegation: a row in .wipnote/delegations-ledger.html, a run folder under
.wipnote/delegate/runs/, and a herdr pane or hc terminal when inside one (headless otherwise,
or with --no-pane). Inside herdr a claude -p run is an interactive worker
instead: wipnote claude in a workers-tab pane with the prompt as its brief, a
known --session-id, workspace trust pre-seeded and a status line that records
cost and tokens. It ends on the brief's result file (or a named failure:
no_result, stop_failure, session_start_timeout, plugin_not_loaded,
error_max_turns, error_max_budget_usd, ...) and wipnote ends it with /exit,
then SIGTERM. --max-turns and --max-budget-usd are enforced by wipnote; other
print-only flags are dropped. It needs a work item; without one, or for a
--resume or --continue run, the claude -p path runs. Prints a status line, the answer (or the end of the log on
failure) and the run page. Exits with the tool's status, 130 if its pane closed.

Only --label enters the ledger; a derived pane title stays in the run folder.
Without --label the pane title is "<title> · <id>" of the work item, or one
derived from the prompt when there is none. The work item defaults to the caller's active claim. Chained commands (pipes,
;) are not supported. Settings: the "delegate" object (layout, maxPanes,
closePane, closeDelay, tailLines, maxReturnLines, leanProfile, leanProfileName,
ccxRunsDir, ccxWaitSeconds, keepDays), merged per key from ~/.wipnote/config.json,
then .wipnote/config.json, then .wipnote/config.local.json (gitignored). The
host path ccxRunsDir is read only from the user and local files. CCX_RUNS_DIR
overrides ccxRunsDir.

agy -p (the Antigravity CLI, also as antigravity --print) runs as given on the host:
its text answer is the result, its progress the log, and no token usage is
recorded. wipnote adds no sandbox or mode flag, so pass agy's own --mode plan or
--sandbox for a read-only run. agy never waits for approval in a print run: it
denies the action, names it on stderr and goes on. --write and --container are refused for it.

codex exec runs with --sandbox read-only, or workspace-write with --write. It
never asks for approval: a blocked command fails and Codex goes on.
danger-full-access is passed, with a warning, only on a host listed in
delegate.codex.dangerFullAccessHosts in ~/.wipnote/config.json. When Codex's
bwrap sandbox fails on this host (a cached probe; see wipnote delegate
doctor) the run is refused with the probe output unless the host opted in.

--container runs the tool in the project's own devcontainer
(.devcontainer/devcontainer.json): devcontainer up, then devcontainer exec
--workspace-folder <root>, with the run folder's paths mapped into the
container. It refuses without the config or the devcontainer CLI. An argv that
is not claude or codex is a ccx task's arguments and runs as claude -p inside.
Codex inside needs this host in dangerFullAccessHosts (bwrap fails there).

A flag that wipnote does not know to keep the work on this computer is refused.
codex exec --cloud PROMPT runs a checked cloud review instead.

Put every wipnote flag before --; all words after it go to the tool. One tool
argv only: pipes, ;, && and redirects are refused, and --help and --version are
not runs. claude -p must not set its own --output-format. A long run blocks until
it ends: on Claude Code run it under the Monitor tool with --progress, which
prints run=R state=started, one state=step line per tool step and a last
state=done line with exit=N, answer=<last.md> and page=<run.html> (state=failed
error="..." when the run was refused). Read the answer from the answer= file.
Show the user the run page, or give them its path. A bare ccx task in the Bash
tool is denied and the denial names the run form to use.`

// delegateRunCmd is `wipnote delegate run [--label] [--work-item] [--no-pane]
// -- <cmd>` (plan-28b4a7f6 slice 8): one codex exec or review, claude -p or
// ccx task, in a herdr pane inside herdr, else headless, with the
// report the retired herdr pane mod printed. The exit status is the tool's.
func delegateRunCmd() *cobra.Command {
	var label, workItem string
	var noPane, write, inContainer, progress bool
	cmd := &cobra.Command{
		Use:   "run [--label L] [--work-item ID] [--no-pane] [--write] [--container] -- <codex exec|codex review|claude -p|agy -p|ccx task> ...",
		Short: "Run one delegated codex, claude -p, agy -p or ccx call and print its report",
		Long:  delegateRunLong,
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if prompt, ok := cloud.ReviewPrompt(args); ok {
				if write || inContainer || progress {
					return fmt.Errorf("delegate run: a cloud review takes no --write, --container or --progress")
				}
				return reviewCloud(cmd, workItem, prompt)
			}
			f := runFlags{noPane: noPane, write: write, container: inContainer}
			if progress {
				f.progress = newRunProgress(cmd.OutOrStdout())
			}
			res, err := runDelegateRun(cmd, args, label, workItem, f)
			if f.progress != nil {
				f.progress.finish(res, err)
			}
			if err != nil {
				return err
			}
			if res.Exit != 0 {
				delegateRunExit(res.Exit)
			}
			return nil
		},
	}
	registerLoadFlag(cmd)
	cmd.Flags().SetInterspersed(false) // the tool's own flags are never wipnote's
	cmd.Flags().StringVar(&label, "label", "", "pane title; the only label the ledger keeps")
	cmd.Flags().StringVar(&workItem, "work-item", "", "work item id (default: the caller's active claim)")
	cmd.Flags().BoolVar(&noPane, "no-pane", false, "run headless even inside herdr")
	cmd.Flags().BoolVar(&write, "write", false, "codex exec: --sandbox workspace-write instead of read-only")
	cmd.Flags().BoolVar(&inContainer, "container", false, "run the tool in the project's own devcontainer")
	cmd.Flags().BoolVar(&progress, "progress", false, "print key=value lines (started, one per tool step, done) instead of the report, for Claude Code's Monitor tool")
	return cmd
}

type runFlags struct {
	noPane, write, container bool
	progress                 *runProgress
}

func runDelegateRun(cmd *cobra.Command, argv []string, label, workItem string, f runFlags) (oneshot.Result, error) {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return oneshot.Result{}, err
	}
	projectDir := filepath.Dir(wipnoteDir)
	if f.container && paths.IsExternalStore(projectDir) {
		return oneshot.Result{}, errContainerExternalStore
	}
	settings := oneshot.LoadSettings(projectDir, cmd.ErrOrStderr())
	if err := checkDelegateLoad(cmd, settings); err != nil {
		return oneshot.Result{}, err
	}
	store, err := runstore.New(projectDir)
	if err != nil {
		return oneshot.Result{}, err
	}
	session := hooks.EnvSessionID("")
	if workItem == "" {
		workItem = gate.ActiveWorkItemForGate(projectDir, session, db.NormaliseAgentID(os.Getenv("WIPNOTE_AGENT_ID")))
	}
	_, workTitle := workItemTitle(wipnoteDir, workItem)
	cwd, _ := os.Getwd()
	env := herdr.EnvFrom(os.Getenv)
	sandbox := codexSandboxOptions(projectDir, f.write)
	for _, n := range sandbox.notes {
		fmt.Fprintln(cmd.ErrOrStderr(), n)
	}
	o := oneshot.Options{
		Argv: argv, Label: label, WorkItem: workItem, WorkTitle: workTitle, CallerSession: session, NoPane: f.noPane, Cwd: cwd,
		Container: f.container, Root: projectDir,
		Sandbox:  sandbox.SandboxOptions,
		Settings: settings, Store: store, Ledger: delegationledger.NewStore(wipnoteDir),
		HerdrEnv: env, PaneLine: delegatePaneLine(projectDir), Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr(),
	}
	if env.InHerdr {
		o.Herdr = herdr.NewClient(env, 0)
		o.Worker = delegateWorkerOptions(wipnoteDir, session)
		o.OnWorkerStart = func() { printStoreTrustLine(cmd.ErrOrStderr(), projectDir) }
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if f.progress != nil {
		o.Stdout, o.OnRun = io.Discard, f.progress.start
	}
	return oneshot.Run(ctx, o)
}

// delegatePaneLine runs this binary's hidden run-pane verb in the pane.
func delegatePaneLine(projectDir string) func(string) string {
	exe, err := os.Executable()
	if err != nil {
		exe = "wipnote"
	}
	return func(runID string) string {
		return oneshot.PaneLine(exe, []string{"delegate", "run-pane"}, projectDir, runID)
	}
}

// delegateRunPaneCmd is the pane worker a run's herdr pane executes: it runs
// the run folder's job.json while the Go viewer follows the log, closes the
// run's ledger row when it is still open, then closes the pane per
// closePane. Internal; launched only by delegate run.
func delegateRunPaneCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "run-pane <run-id>",
		Short:  "Run a delegate run's job inside its herdr pane (internal)",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			wipnoteDir, err := findWipnoteDir()
			if err != nil {
				return err
			}
			store, err := runstore.New(filepath.Dir(wipnoteDir))
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			code := oneshot.RunPane(ctx, oneshot.PaneOptions{
				Store: store, RunID: args[0], Herdr: herdr.NewClient(herdr.EnvFrom(os.Getenv), 0), Out: cmd.OutOrStdout(),
				Ledger: delegationledger.NewStore(wipnoteDir),
			})
			if code != 0 {
				delegateRunExit(code)
			}
			return nil
		},
	}
}
