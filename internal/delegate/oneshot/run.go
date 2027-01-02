package oneshot

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
	"github.com/shakestzd/wipnote/internal/delegate/codex"
	"github.com/shakestzd/wipnote/internal/delegate/container"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/render"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gate"
)

// Options are one `wipnote delegate run`.
type Options struct {
	Argv          []string // the tool argv after --
	Label         string   // explicit --label: the only label the ledger keeps
	WorkItem      string   // the row's work item (the caller resolves the default)
	WorkTitle     string   // the work item's title, for the pane label
	CallerSession string
	NoPane        bool // force headless inside herdr
	// OnWorkerStart runs once an interactive Claude worker has started, and not
	// for a run that stays claude -p, including one whose worker failed to
	// start. The caller checks store trust there, so a headless run writes
	// nothing to Claude Code's config (bug-65bf54aa). The worker's own launcher
	// sets the trust before it starts claude.
	OnWorkerStart func()
	// Container runs the tool in the project's own devcontainer (slice 21);
	// Root is the project root, the --workspace-folder.
	Container bool
	Root      string
	Cwd       string
	Settings  Settings
	Sandbox   SandboxOptions // codex exec's sandbox ladder (slice 12)
	Store     *runstore.Store
	Ledger    *delegationledger.Store
	Herdr     herdr.Client // nil outside herdr
	HerdrEnv  herdr.Env
	// PaneLine is the shell line that runs the pane worker for a run id.
	PaneLine  func(runID string) string
	CodexHome string // where codex profiles live; CODEX_HOME or ~/.codex when empty
	Stdout    io.Writer
	Stderr    io.Writer
	Poll      time.Duration // pane wait; 1 s (the mod's) when zero
	// Worker makes a claude -p run inside herdr an interactive worker
	// (slice 22); nil keeps the claude -p pane path.
	Worker *WorkerOptions
	// OnRun, when set, is called once the run folder exists, before the
	// tool starts; delegate run --progress follows the run from it.
	OnRun func(rf *runstore.RunFolder)

	sandbox codex.Mode // the ladder's decision, set by Run
}

func (o Options) poll() time.Duration {
	if o.Poll > 0 {
		return o.Poll
	}
	return time.Second
}

// Result is how the run ended.
type Result struct {
	RunID     string
	Exit      int
	EndReason string
}

// Run classifies the argv, opens the ledger row and the run folder, runs the
// tool in a herdr pane (inside herdr) or headless, prints the report, closes
// and enriches the row and sweeps old runs. A refused argv returns an error
// before anything is written, as is a codex exec the sandbox ladder refuses. Exit is the tool's; 130 when its pane closed.
func Run(ctx context.Context, o Options) (Result, error) {
	r, err := classify(o)
	if err != nil {
		return Result{}, err
	}
	if err := cloudgate.Check(r.Argv); err != nil {
		return Result{}, fmt.Errorf("delegate run: %w", err)
	}
	if err := checkContainer(o, r); err != nil {
		return Result{}, err
	}
	if o.sandbox, err = sandboxFor(ctx, o, r); err != nil {
		return Result{}, err
	}
	if res, ok, err := runClaudeWorker(ctx, o, r); ok || err != nil {
		return res, err
	}
	rec, err := o.Ledger.Open(delegationledger.Record{
		Mode: delegationledger.ModeOneshot, Harness: string(r.Kind), Label: strings.TrimSpace(o.Label),
		WorkItem: o.WorkItem, CallerSession: o.CallerSession, Host: ledgerHost(o, r), Model: session.FlagValue(r.Argv),
	})
	if err != nil {
		return Result{}, err
	}
	rf, err := o.Store.CreateRun(rec.ID)
	if err != nil {
		_ = o.Ledger.Close(rec.ID, delegationledger.CloseInfo{Reason: delegationledger.EndGone})
		return Result{}, err
	}
	if o.OnRun != nil {
		o.OnRun(rf)
	}
	res, err := runFolder(ctx, o, r, rf)
	if err != nil {
		return res, err
	}
	if o.Container {
		// The tool's hooks inside wrote only their own files: fold them
		// in before the row closes.
		_, err := container.Fold(filepath.Dir(o.Store.Root()), rf.Dir())
		container.Report(o.Stderr, err)
	}
	closeRow(o.Ledger, rf, res)
	sweep(o)
	return res, nil
}

// ledgerHost: ccx means container Claude (decision C), and --container runs
// in the project's devcontainer.
func ledgerHost(o Options, r Recipe) string {
	if r.Kind == KindCcx || o.Container {
		return "container"
	}
	return "host"
}

// paneLabel is the run's pane title: an explicit --label, else
// "<title> · <id>" for a run with a work item, else the derived label. Only
// the explicit label ever reaches the ledger.
func paneLabel(o Options, r Recipe) string {
	if label := strings.TrimSpace(o.Label); label != "" {
		return label
	}
	if id := strings.TrimSpace(o.WorkItem); id != "" {
		return herdr.WorkLabel(id, o.WorkTitle)
	}
	return r.DerivedLabel()
}

func runFolder(ctx context.Context, o Options, r Recipe, rf *runstore.RunFolder) (Result, error) {
	_ = rf.WriteLabel(paneLabel(o, r))
	job := buildJob(o, r, rf)
	res := Result{RunID: rf.ID(), EndReason: delegationledger.EndExit}
	exit, closed, err := dispatch(ctx, o, r, rf, job)
	if err != nil {
		return res, err
	}
	res.Exit = exit
	if ctx.Err() != nil && !closed {
		res.EndReason = delegationledger.EndStop // interrupted: the tool was stopped
	}
	page, _ := render.WritePage(rf)
	if closed {
		res.EndReason = delegationledger.EndPaneClosed
		return res, nil
	}
	printReport(o, r, rf, page)
	return res, nil
}

func buildJob(o Options, r Recipe, rf *runstore.RunFolder) Job {
	home := o.CodexHome
	if home == "" {
		home = codexHome()
	}
	lean := o.Settings.leanProfile()
	if o.Container {
		lean = "" // the host's codex profiles are not the container's
	}
	argv := r.Command(CommandOptions{LastFile: filepath.Join(rf.Dir(), runstore.FileLastMD),
		LeanProfile: lean, CodexHome: home, Sandbox: o.sandbox})
	if o.sandbox == codex.WorkspaceWrite && !o.Container {
		for _, root := range gate.CheckLockRoots(o.Stderr) {
			argv = slices.Insert(argv, 2, "--add-dir", root)
		}
	}
	own, _ := r.OwnLastFile()
	job := Job{Kind: r.Kind, Argv: argv, Cwd: o.Cwd, OwnLast: own, CcxRuns: ccxRunsDir(o.Settings.CcxRunsDir),
		CcxWaitMS: o.Settings.ccxWait().Milliseconds(), ClosePane: o.Settings.ClosePane, CloseDelay: o.Settings.CloseDelay}
	if o.Container {
		job.Container = &ContainerJob{Root: o.Root, Env: container.WorkerEnv(rf.ID(), o.CallerSession)}
	}
	return job
}

func codexHome() string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

// inHerdr: a pane needs a herdr or hc context, a client and its binary. Core
// reports its own missing binary on the first call, and placePane then runs
// the job headless.
func (o Options) inHerdr() bool {
	if o.NoPane || o.Herdr == nil || !o.HerdrEnv.InHerdr {
		return false
	}
	if _, ok := o.Herdr.(*herdr.CLI); ok {
		if _, err := exec.LookPath("herdr"); err != nil {
			return false
		}
	}
	return true
}

// dispatch runs the job in a pane when it can have one, else headless.
func dispatch(ctx context.Context, o Options, r Recipe, rf *runstore.RunFolder, job Job) (exit int, closed bool, err error) {
	if o.inHerdr() {
		pane, registry, note := placePane(ctx, o)
		if note != "" {
			io.WriteString(o.Stdout, note+"\n")
		}
		if pane != "" {
			job.Pane, job.Registry = string(pane), registry
			if err := writeJob(rf, job); err == nil {
				_ = rf.WriteHost(runstore.HostHerdr)
				exit, closed, ok, err := runInPane(ctx, o, rf, r, pane)
				if ok || err != nil {
					return exit, closed, err
				}
			}
			unregister(registry, pane)
			_ = o.Herdr.Close(ctx, pane) // herdr would not run the line: leave no empty pane
			job.Pane, job.Registry = "", ""
		}
	}
	_ = writeJob(rf, job)
	_ = rf.WriteHost(runstore.HostNone)
	return Execute(ctx, rf, job), false, nil
}

func printReport(o Options, r Recipe, rf *runstore.RunFolder, page string) {
	info, _ := rf.Read()
	read := func(name string) string {
		b, _, _ := rf.ReadFrom(name, 0)
		return string(b)
	}
	if r.Kind == KindCcx {
		out, errOut := CcxReport(CcxReportInput{Dir: rf.Dir(), Out: read(runstore.FileOut), Err: read(runstore.FileRawLog),
			MaxLines: o.Settings.MaxReturnLines, Page: page})
		io.WriteString(o.Stdout, out)
		io.WriteString(o.Stderr, errOut)
		return
	}
	var secs int64
	if !info.Start.IsZero() && !info.End.IsZero() {
		secs = int64(info.End.Sub(info.Start) / time.Second)
	}
	io.WriteString(o.Stdout, Report(ReportInput{Name: r.Name(), Dir: rf.Dir(), Exit: info.Exit, Seconds: secs, Usage: info.Usage,
		Last: read(runstore.FileLastMD), CleanLog: read(runstore.FileCleanLog),
		TailLines: o.Settings.TailLines, MaxLines: o.Settings.MaxReturnLines, Page: page}))
}

// closeRow stamps the end and the usage the run folder recorded. Both the
// caller and the pane worker call it; the ledger closes only an open row,
// under its lock (rule F-1), and an unchanged enrich writes nothing.
func closeRow(l *delegationledger.Store, rf *runstore.RunFolder, res Result) {
	exit := res.Exit
	_ = l.Close(res.RunID, delegationledger.CloseInfo{Ended: time.Now().UTC(), Exit: &exit, Reason: res.EndReason})
	enrichRow(l, rf, res.RunID)
}

// sweep removes finished runs and ccx claims older than keepDays (the
// mod's 7-day sweep). There are no generated scripts to sweep.
func sweep(o Options) {
	keep := o.Settings.keepAge()
	now := time.Now()
	// A container run's late own files are folded first; a folder still
	// holding unfolded ones is kept.
	_, err := container.FoldPending(filepath.Dir(o.Store.Root()))
	container.Report(o.Stderr, err)
	_, _ = o.Store.SweepExcept(now, keep, container.Unfolded)
	sweepClaims(keep, now)
}
